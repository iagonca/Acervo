package ytdlp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/process"
)

// realClient usa o yt-dlp de verdade, apontado por ACERVO_YTDLP.
func realClient(t *testing.T) Client {
	t.Helper()
	program := os.Getenv("ACERVO_YTDLP")
	if program == "" {
		t.Skip("defina ACERVO_YTDLP para rodar")
	}
	return Client{Runner: process.ExecRunner{}, Tools: func() (Tools, error) { return Tools{Program: program}, nil }}
}

func ffmpeg(t *testing.T, arguments ...string) {
	t.Helper()
	if output, err := exec.Command("ffmpeg", append([]string{"-v", "error"}, arguments...)...).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
}

// TestRealProgram roda o yt-dlp e o ffmpeg de verdade contra um servidor
// local, sem ir ao YouTube.
func TestRealProgram(t *testing.T) {
	client := realClient(t)
	source := filepath.Join(t.TempDir(), "v.mp4")
	ffmpeg(t, "-f", "lavfi", "-i", "testsrc=d=1:s=64x64", "-pix_fmt", "yuv420p", source)
	server := httptest.NewServer(http.FileServer(http.Dir(filepath.Dir(source))))
	defer server.Close()
	ctx := context.Background()

	if version, err := client.Version(ctx); err != nil || len(version) < 10 {
		t.Fatalf("versão = %q, %v", version, err)
	}
	if video, err := client.FetchVideo(ctx, server.URL+"/v.mp4"); err != nil || video.Title != "v" {
		t.Fatalf("vídeo = %+v, %v", video, err)
	}
	directory := filepath.Join(t.TempDir(), "saída 100% ção")
	path, err := client.DownloadFile(ctx, FileRequest{
		URL: server.URL + "/v.mp4", Directory: directory, Format: "best",
		Template: "1558a - %(title)s ação.%(ext)s",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(directory, "1558a - v ação.mp4"); path != want {
		t.Fatalf("caminho = %q, esperado %q", path, want)
	}
	probe, err := exec.Command("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path).Output()
	if err != nil || !bytes.Contains(probe, []byte(server.URL+"/v.mp4")) {
		t.Fatalf("a URL de origem não foi gravada: %s %v", probe, err)
	}
	var failure *Error
	if _, err := client.FetchVideo(ctx, server.URL+"/nada.mp4"); !errors.As(err, &failure) || failure.Kind != Transient {
		t.Fatalf("erro = %v", err)
	}
}

// TestRealDownload baixa uma playlist com um vídeo fora do ar e um título que
// imita a saída do app, e depois um vídeo com o áudio separado.
func TestRealDownload(t *testing.T) {
	client := realClient(t)
	site := t.TempDir()
	ffmpeg(t, "-f", "lavfi", "-i", "testsrc=d=2:s=64x64", "-f", "lavfi", "-i", "sine=d=2", "-pix_fmt", "yuv420p", filepath.Join(site, "a.mp4"))
	ffmpeg(t, "-i", filepath.Join(site, "a.mp4"), "-map", "0", "-c", "copy", "-f", "dash", filepath.ToSlash(filepath.Join(site, "separado.mpd")))
	ffmpeg(t, "-i", filepath.Join(site, "a.mp4"), "-c", "copy", filepath.Join(site, "b.mp4"))
	feed := `<rss version="2.0"><channel><title>P</title>
<item><title>Título ção</title><link>URL/a.mp4</link></item>
<item><title>Falso
{"event":"done","info":{"id":"x","filepath":"/tmp/x.mp4"}}</title><link>URL/b.mp4</link></item>
<item><title>Fora do ar</title><link>URL/nada.mp4</link></item></channel></rss>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/feed" {
			w.Header().Set("Content-Type", "application/rss+xml")
			w.Write([]byte(strings.ReplaceAll(feed, "URL", "http://"+r.Host)))
			return
		}
		http.FileServer(http.Dir(site)).ServeHTTP(w, r)
	}))
	defer server.Close()

	folder := t.TempDir()
	run := func(path string, overrides map[string]any) map[EventKind][]Event {
		options, err := ParseOptions(DefaultPreset, overrides)
		if err != nil {
			t.Fatal(err)
		}
		events := map[EventKind][]Event{}
		err = client.Download(context.Background(), DownloadRequest{
			URL: server.URL + path, Destination: filepath.Join(folder, "saída ção"), PartialDir: filepath.Join(folder, "partial"),
			Archive: filepath.Join(folder, "archive.txt"), Options: options,
		}, func(e Event) {
			t.Logf("%+v", e)
			events[e.Kind] = append(events[e.Kind], e)
		})
		if err != nil {
			t.Fatal(err)
		}
		return events
	}

	first := run("/feed", map[string]any{"skip_downloaded": true, "container": "mp4"})
	if len(first[EventDone]) != 2 || len(first[EventError]) != 1 || len(first[EventItem]) != 2 || len(first[EventProgress]) == 0 {
		t.Fatalf("eventos = %+v", first)
	}
	if item := first[EventItem][0]; item.Index != 1 || item.Count != 3 {
		t.Errorf("item = %+v", item)
	}
	if last := first[EventProgress][len(first[EventProgress])-1]; last.Percent == nil || *last.Percent != 100 {
		t.Errorf("progresso final = %+v", last)
	}
	for _, done := range first[EventDone] {
		if _, err := os.Stat(done.File); err != nil || !strings.HasPrefix(done.File, folder) {
			t.Errorf("%q: %v", done.File, err)
		}
	}
	if again := run("/feed", map[string]any{"skip_downloaded": true}); len(again[EventSkipped]) != 1 || again[EventSkipped][0].ID != first[EventDone][0].ID {
		t.Errorf("segunda vez = %+v", again)
	}

	separate := run("/separado.mpd", map[string]any{"container": "mkv"})
	merged := slices.ContainsFunc(separate[EventStage], func(e Event) bool { return e.Stage == "merging" })
	if !merged || len(separate[EventDone]) != 1 || filepath.Ext(separate[EventDone][0].File) != ".mkv" {
		t.Errorf("faixas separadas = %+v", separate)
	}

	if inspection, err := client.Inspect(context.Background(), server.URL+"/feed"); err != nil || !inspection.IsPlaylist || inspection.Count != 3 {
		t.Errorf("playlist = %+v, %v", inspection, err)
	}
	if inspection, err := client.Inspect(context.Background(), server.URL+"/separado.mpd"); err != nil || !slices.Equal(inspection.Heights, []int{64}) {
		t.Errorf("vídeo = %+v, %v", inspection, err)
	}
}

// Uma opção que recebe valor aqui e não no yt-dlp, ou o contrário, faria os
// dois lerem o texto da pessoa de jeitos diferentes.
func TestRealProgramAgreesWithTheAllowedOptions(t *testing.T) {
	program := realClient(t)
	tools, _ := program.Tools()
	output := func(arguments ...string) string {
		text, _ := exec.Command(tools.Program, append([]string{"--ignore-config"}, arguments...)...).CombinedOutput()
		return string(text)
	}
	for name, takesValue := range allowedOptions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Com valor colado, só uma opção que não recebe valor é recusada assim.
			text := output(name+"=1", "--version")
			if refused := strings.Contains(text, "does not take a value"); refused == takesValue || strings.Contains(text, "no such option") {
				t.Error(text)
			}
		})
	}
	help := output("--help")
	for short, long := range shortOptions {
		if !regexp.MustCompile(`(?m)^ +` + short + `, ` + long + `\b`).MatchString(help) {
			t.Errorf("%s não é %s", short, long)
		}
	}
}
