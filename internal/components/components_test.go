package components

import (
	"archive/zip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

const helloHash = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9" // "hello world"

func TestDownloadWritesFileAndReportsProgress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello world"))
	}))
	defer server.Close()

	destination := filepath.Join(t.TempDir(), "sub", "file.bin")
	var lastDone, lastTotal int64
	err := Download(context.Background(), server.Client(), server.URL, destination,
		func(done, total int64) { lastDone, lastTotal = done, total })
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(destination); string(data) != "hello world" {
		t.Fatalf("conteúdo = %q", data)
	}
	if lastDone != 11 || lastTotal != 11 {
		t.Fatalf("progresso final = %d/%d", lastDone, lastTotal)
	}
	if _, err := os.Stat(destination + ".part"); !os.IsNotExist(err) {
		t.Fatal(".part deixado para trás")
	}
}

func TestDownloadFailureKeepsExistingFile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	destination := filepath.Join(t.TempDir(), "file.bin")
	os.WriteFile(destination, []byte("versão boa"), 0o644)

	err := Download(context.Background(), server.Client(), server.URL, destination, nil)
	if !errors.Is(err, ErrUnexpectedStatus) {
		t.Fatalf("esperava ErrUnexpectedStatus, veio %v", err)
	}
	if data, _ := os.ReadFile(destination); string(data) != "versão boa" {
		t.Fatal("o arquivo existente foi alterado por um download que falhou")
	}
}

func TestDownloadVerifiedKeepsOnlyTheExpectedContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello world"))
	}))
	defer server.Close()
	destination := filepath.Join(t.TempDir(), "file.bin")
	if err := DownloadVerified(context.Background(), server.Client(), server.URL, strings.ToUpper(helloHash), destination, nil); err != nil {
		t.Fatalf("hash certo recusado: %v", err)
	}
	for _, wrong := range []string{strings.Repeat("0", 64), "", helloHash[:63]} {
		err := DownloadVerified(context.Background(), server.Client(), server.URL, wrong, destination, nil)
		if !errors.Is(err, ErrChecksumMismatch) {
			t.Fatalf("aceitou o hash %q: %v", wrong, err)
		}
		if _, err := os.Stat(destination); err == nil {
			t.Fatal("o arquivo recusado ficou no disco")
		}
	}
}

func TestOnlyHTTPSEvenAfterARedirect(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("o pedido sem HTTPS saiu")
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.RedirectHandler(plain.URL, http.StatusFound))
	defer secure.Close()
	client := NewHTTPClient(time.Minute)
	client.Transport = httpsOnly{secure.Client().Transport}
	for _, url := range []string{plain.URL, secure.URL} {
		if _, err := Fetch(context.Background(), client, url); !errors.Is(err, errNotHTTPS) {
			t.Errorf("%s: %v", url, err)
		}
	}
}

func TestFetchRefusesAHugeAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(make([]byte, maxFetchSize+1))
	}))
	defer server.Close()
	if _, err := Fetch(context.Background(), server.Client(), server.URL); !errors.Is(err, errTooLarge) {
		t.Fatalf("esperava errTooLarge, veio %v", err)
	}
}

func TestDownloadStopsAtTheLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		block := make([]byte, 1<<20)
		for r.Context().Err() == nil {
			if _, err := w.Write(block); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	if err := Download(context.Background(), server.Client(), server.URL, filepath.Join(dir, "x"), nil); !errors.Is(err, errTooLarge) {
		t.Fatalf("esperava errTooLarge, veio %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("sobrou %v", left)
	}
}

func TestParseChecksum(t *testing.T) {
	list := "aaa  yt-dlp\r\n" + helloHash + " *yt-dlp.exe\nbbb  yt-dlp.exe.zip\n"
	if got, err := ParseChecksum(list, "yt-dlp.exe"); err != nil || got != helloHash {
		t.Fatalf("ParseChecksum = %q, %v", got, err)
	}
	for _, bad := range []string{"", helloHash, helloHash + "  outro.exe"} {
		if _, err := ParseChecksum(bad, "yt-dlp.exe"); err == nil {
			t.Errorf("achou um hash em %q", bad)
		}
	}
}

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.zip")
	file, _ := os.Create(path)
	writer := zip.NewWriter(file)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		w, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(entries[name]))
	}
	writer.Close()
	file.Close()
	return path
}

func TestExtractFilesTakesOnlyTheNamedOnes(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"ffmpeg-9.0.2-essentials_build/bin/ffmpeg.exe":  "ff",
		"ffmpeg-9.0.2-essentials_build/bin/ffprobe.exe": "fp",
		"ffmpeg-9.0.2-essentials_build/bin/ffplay.exe":  "no",
		"ffmpeg-9.0.2-essentials_build/README.txt":      "no",
	})
	destination := filepath.Join(t.TempDir(), "tools")
	if err := ExtractFiles(zipPath, destination, "ffmpeg.exe", "ffprobe.exe"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(destination)
	if len(entries) != 2 || entries[0].Name() != "ffmpeg.exe" || entries[1].Name() != "ffprobe.exe" {
		t.Fatalf("extraídos: %v", entries)
	}
	if err := ExtractFiles(zipPath, destination, "ausente.exe"); err == nil {
		t.Fatal("o arquivo que falta no zip deveria dar erro")
	}
}

func TestExtractNeverWritesOutsideTheDestination(t *testing.T) {
	zipPath := makeZip(t, map[string]string{"../../x.exe": "a", "..\\..\\x.exe": "b", "/etc/x.exe": "c"})
	root := t.TempDir()
	destination := filepath.Join(root, "a", "b")
	if err := ExtractFiles(zipPath, destination, "x.exe"); err != nil {
		t.Fatal(err)
	}
	var files []string
	filepath.WalkDir(root, func(path string, entry os.DirEntry, _ error) error {
		if !entry.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if len(files) != 1 || files[0] != filepath.Join(destination, "x.exe") {
		t.Fatalf("gravados: %v", files)
	}
}
