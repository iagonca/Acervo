package homilies

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/ytdlp"
)

// Estes testes cobrem o que o app faz diferente do antigo serviço em Python.
// O resto está em golden_test.go.

type fakeYouTube struct {
	entries  []ytdlp.Entry
	failures map[string]string
	// onDownload roda antes de cada download.
	onDownload func(videoID string)
	fetched    []string
}

func (f *fakeYouTube) ListPlaylist(context.Context, string) (ytdlp.Playlist, error) {
	return ytdlp.Playlist{Declared: len(f.entries), Entries: f.entries}, nil
}

func (f *fakeYouTube) FetchVideo(_ context.Context, url string) (ytdlp.Video, error) {
	videoID := strings.TrimPrefix(url, watchURL(""))
	f.fetched = append(f.fetched, videoID)
	if message := f.failures[videoID]; message != "" {
		return ytdlp.Video{}, goldenError(message)
	}
	return ytdlp.Video{Title: "Título " + videoID, UploadDate: "20261222"}, nil
}

func (f *fakeYouTube) DownloadFile(ctx context.Context, request ytdlp.FileRequest) (string, error) {
	videoID := strings.TrimPrefix(request.URL, watchURL(""))
	if f.onDownload != nil {
		f.onDownload(videoID)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	path := filepath.Join(request.Directory, strings.NewReplacer("%(title)s", "Título "+videoID, "%(ext)s", "mp4").Replace(request.Template))
	return path, os.WriteFile(path, []byte("video"), 0o644)
}

func newTestService(t *testing.T, youtube YouTube, files ...string) (*Service, Config) {
	t.Helper()
	root := t.TempDir()
	config := defaultConfig()
	config.DestinationDir = filepath.Join(root, "Homilias")
	config.DataDir = filepath.Join(root, "data")
	config.StagingDir = filepath.Join(root, "staging")
	if err := os.MkdirAll(config.DestinationDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(config.DestinationDir, name), []byte("antigo"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := New(youtube, filepath.Join(root, "config.json"), config.DataDir)
	if err := service.saveConfig(config); err != nil {
		t.Fatal(err)
	}
	return service, config
}

func mustState(t *testing.T, config Config) *state {
	t.Helper()
	current, err := readState(config.stateFile())
	if err != nil {
		t.Fatal(err)
	}
	return current
}

func videos(files []string) []string {
	return slices.DeleteFunc(files, func(name string) bool { return filepath.Ext(name) != ".mp4" })
}

func listDirectory(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestBlockedByYouTubeStopsWithoutSpendingAttempts(t *testing.T) {
	for _, message := range []string{
		"[youtube] b: Sign in to confirm you’re not a bot",
		"[youtube] b: Video unavailable. This content isn't available, try again later. The current session has been rate-limited by YouTube for up to an hour",
	} {
		youtube := &fakeYouTube{entries: []ytdlp.Entry{{ID: "c"}, {ID: "b"}, {ID: "a"}}, failures: map[string]string{"b": message}}
		service, config := newTestService(t, youtube)
		result, err := service.Sync(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.Fatal != blockedMessage || len(result.Downloaded) != 1 {
			t.Fatalf("resultado = %+v", result)
		}
		if !slices.Equal(youtube.fetched, []string{"a", "b"}) {
			t.Fatalf("insistiu depois do bloqueio: %v", youtube.fetched)
		}
		current := mustState(t, config)
		if len(current.Pending) != 0 || len(current.Unavailable) != 0 || len(current.Downloaded) != 1 {
			t.Fatalf("estado = %+v", current)
		}
	}
}

func TestInterruptionIsNotAFailure(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	reason := errors.New("a pessoa parou")
	youtube := &fakeYouTube{entries: []ytdlp.Entry{{ID: "b"}, {ID: "a"}}, onDownload: func(videoID string) {
		if videoID == "b" {
			cancel(reason)
		}
	}}
	service, config := newTestService(t, youtube)
	if _, err := service.Sync(ctx, nil); !errors.Is(err, reason) {
		t.Fatalf("erro = %v", err)
	}
	current := mustState(t, config)
	if len(current.Downloaded) != 1 || len(current.Pending) != 0 || current.LastRun != "" {
		t.Fatalf("estado = %+v", current)
	}
	if files := listDirectory(t, config.DestinationDir); !slices.Equal(files, []string{"0001 - Título a.mp4"}) {
		t.Fatalf("arquivos = %v", files)
	}
}

func TestCancelAfterTheWorkIsDoneStillReports(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	service, config := newTestService(t, &fakeYouTube{})
	service.Log = func(message string) {
		if message == "Nada novo." {
			cancel()
		}
	}
	if _, err := service.Sync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || mustState(t, config).LastRun == "" {
		t.Fatal("a sincronização concluída não foi registrada")
	}
}

func TestMissingFolderDoesNotRestartTheNumbering(t *testing.T) {
	youtube := &fakeYouTube{entries: []ytdlp.Entry{{ID: "b"}, {ID: "a"}}}
	service, config := newTestService(t, youtube)
	current := newState()
	current.Downloaded["a"] = downloadRecord{Number: "1600"}
	if err := service.saveState(config, current); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(config.DestinationDir); err != nil {
		t.Fatal(err)
	}
	result, err := service.Sync(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Fatal, "OneDrive") || len(youtube.fetched) != 0 {
		t.Fatalf("resultado = %+v, consultas = %v", result, youtube.fetched)
	}
	if _, err := os.Stat(config.DestinationDir); err == nil {
		t.Fatal("a pasta que sumiu foi recriada")
	}
}

func TestVideoListedTwiceIsDownloadedOnce(t *testing.T) {
	entries := []ytdlp.Entry{{ID: "a"}, {ID: "b"}, {ID: "a"}}
	for _, forced := range [][]string{nil, {"a"}, {"a", "a", "fora"}} {
		service, config := newTestService(t, &fakeYouTube{entries: entries})
		if _, err := service.Sync(context.Background(), forced); err != nil {
			t.Fatal(err)
		}
		want := 2
		if len(forced) == 3 {
			want = 3
		}
		if files := videos(listDirectory(t, config.DestinationDir)); len(files) != want {
			t.Fatalf("forced %v: arquivos = %v", forced, files)
		}
	}
}

func TestDeliverNeverOverwrites(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(t.TempDir(), "0001 - A.mp4")
	existing := filepath.Join(directory, "0001 - A.mp4")
	os.WriteFile(source, []byte("novo"), 0o644)
	os.WriteFile(existing, []byte("antigo"), 0o644)
	if _, err := deliver(source, directory); err == nil {
		t.Fatal("sobrescreveu sem erro")
	}
	if content, _ := os.ReadFile(existing); string(content) != "antigo" {
		t.Fatalf("conteúdo = %q", content)
	}
}

func TestUnreadableStateIsKeptForInspection(t *testing.T) {
	service, config := newTestService(t, &fakeYouTube{})
	os.MkdirAll(config.DataDir, 0o755)
	os.WriteFile(config.stateFile(), []byte(`{"downloaded": {`), 0o644)
	if _, err := service.Status(); err != nil {
		t.Fatal(err)
	}
	if kept, err := os.ReadFile(config.stateFile() + ".corrupt"); err != nil || string(kept) != `{"downloaded": {` {
		t.Fatalf("cópia = %q, %v", kept, err)
	}
}

func TestIncompleteConfigIsReported(t *testing.T) {
	for _, name := range []string{"OneDriveCommercial", "OneDriveConsumer", "OneDrive"} {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	root := t.TempDir()
	service := New(&fakeYouTube{}, filepath.Join(root, "config.json"), filepath.Join(root, "data"))
	if _, err := service.Status(); !errors.Is(err, ErrIncompleteConfig) {
		t.Fatalf("erro = %v", err)
	}
	destination := filepath.Join(root, "Homilias")
	if err := service.SetDestination(destination); err != nil {
		t.Fatal(err)
	}
	if status, err := service.Status(); err != nil || status.DestinationDir != destination || status.NextNumber != "0001" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if err := service.SetDestination("relativa"); err == nil {
		t.Fatal("aceitou caminho relativo")
	}
}

func TestRebuildReadsTheIDsFromTheFiles(t *testing.T) {
	service, config := newTestService(t, &fakeYouTube{}, "0001 - A.mp4", "0002 - B.mp4", "0003 - C.mp4")
	service.ReadVideoID = func(_ context.Context, path string) (string, error) {
		switch filepath.Base(path) {
		case "0001 - A.mp4":
			return videoIDFromProbe([]byte(`{"format":{"tags":{"title":"A","comment":"https://www.youtube.com/watch?v=abcdefghijk"}}}`))
		case "0002 - B.mp4":
			return videoIDFromProbe([]byte(`{"format":{}}`))
		}
		return "", errors.New("ilegível")
	}
	recovered, err := service.Rebuild(context.Background())
	if err != nil || recovered != 1 {
		t.Fatalf("recuperados = %d, %v", recovered, err)
	}
	if record := mustState(t, config).Downloaded["abcdefghijk"]; record.Number != "0001" || record.FileName != "0001 - A.mp4" {
		t.Fatalf("registro = %+v", record)
	}
}
