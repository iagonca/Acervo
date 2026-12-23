package downloader

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/modules"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/process"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// successEvents é a saída do yt-dlp; "@" é o marcador da execução.
const successEvents = `@{"event":"item","info":{"id":"v1","title":"Vídeo 1"}}
@{"event":"progress","info":{"id":"v1"},"progress":{"status":"downloading","downloaded_bytes":500,"total_bytes":1000}}
@{"event":"stage","info":{"id":"v1"},"progress":{"status":"started","postprocessor":"Merger"}}
@{"event":"done","info":{"id":"v1","filepath":"/tmp/dest/Vídeo 1.mp4"}}
`

type harness struct {
	module *Module
	runner *process.FakeRunner
	layout paths.Layout
	store  *config.Store
	dest   string

	mu    sync.Mutex
	gates map[string]chan struct{} // URL → libera o download
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	root := t.TempDir()
	store, _ := config.Open(filepath.Join(root, config.FileName))
	h := &harness{layout: paths.Layout{Root: root}, store: store,
		dest: filepath.Join(root, "Videos"), gates: map[string]chan struct{}{}}
	h.runner = &process.FakeRunner{Handler: h.handle}
	h.module = h.newModule()
	return h
}

func (h *harness) newModule() *Module {
	return New(Deps{
		YtDlp:  ytdlp.Client{Runner: h.runner, Tools: func() (ytdlp.Tools, error) { return ytdlp.Tools{Program: "yt-dlp"}, nil }},
		Layout: h.layout,
		Config: h.store,
	})
}

// handle imita o yt-dlp e responde conforme o link.
func (h *harness) handle(cmd process.Command) (process.Result, error) {
	url := cmd.Args[len(cmd.Args)-1]
	h.mu.Lock()
	gate := h.gates[url]
	h.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if strings.Contains(url, "falha") {
		return process.Result{ExitCode: 1, Stdout: []byte("ERROR: Video unavailable\n")}, nil
	}
	marker := ""
	for _, argument := range cmd.Args {
		if text, found := strings.CutPrefix(argument, "before_dl:"); found {
			marker, _, _ = strings.Cut(text, "{")
		}
	}
	return process.Result{Stdout: []byte(strings.ReplaceAll(successEvents, "@", marker))}, nil
}

func (h *harness) hold(url string) chan struct{} {
	gate := make(chan struct{})
	h.mu.Lock()
	h.gates[url] = gate
	h.mu.Unlock()
	return gate
}

func (h *harness) start(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	// Roda antes da limpeza da pasta temporária (as limpezas são LIFO).
	t.Cleanup(func() { cancel(); h.module.Wait() })
	h.module.Start(ctx)
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condição não atingida a tempo")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *harness) state(t *testing.T, id string) JobState {
	job, err := h.module.Job(id)
	if err != nil {
		t.Fatal(err)
	}
	return job.State
}

func TestSuccessfulJobTracksItemsAndPassesAppFolders(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	job, err := h.module.Enqueue(Request{
		URLs: []string{"https://youtu.be/a"}, Destination: h.dest, Options: map[string]any{"skip_downloaded": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return h.state(t, job.ID) == JobDone })

	done, _ := h.module.Job(job.ID)
	if len(done.Items) != 1 || !done.Items[0].Done || done.Items[0].File != filepath.FromSlash("/tmp/dest/Vídeo 1.mp4") {
		t.Fatalf("itens = %+v", done.Items[0])
	}
	if done.OK != 1 || done.Request.Preset != "best_video" {
		t.Fatalf("pedido = %+v", done)
	}
	args := strings.Join(h.runner.Calls()[0].Args, " ")
	if !strings.Contains(args, "temp:"+h.layout.DownloaderPartial()) || !strings.Contains(args, h.layout.DownloaderArchive()) {
		t.Fatalf("pastas do app não foram passadas: %v", args)
	}
}

func TestFailedJobKeepsTheErrors(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	job, _ := h.module.Enqueue(Request{URLs: []string{"https://youtu.be/falha"}, Destination: h.dest})
	waitFor(t, func() bool { return h.state(t, job.ID) == JobFailed })
	failed, _ := h.module.Job(job.ID)
	if len(failed.Errors) != 1 || failed.Errors[0] != "Video unavailable" {
		t.Fatalf("erros = %v", failed.Errors)
	}
}

func TestOneFailedLinkDoesNotStopTheNext(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	job, _ := h.module.Enqueue(Request{URLs: []string{"https://youtu.be/falha", "https://youtu.be/a"}, Destination: h.dest})
	waitFor(t, func() bool { return h.state(t, job.ID) == JobFailed })
	finished, _ := h.module.Job(job.ID)
	if finished.OK != 1 || finished.Failed != 1 || !finished.HasFiles() {
		t.Fatalf("pedido = %+v", finished)
	}
}

func TestConcurrencyLimitAndCancel(t *testing.T) {
	h := newHarness(t)
	h.store.Update(func(c *config.Config) { c.Downloader.Concurrency = 1 })
	gateA := h.hold("https://youtu.be/a")
	h.start(t)

	first, _ := h.module.Enqueue(Request{URLs: []string{"https://youtu.be/a"}, Destination: h.dest})
	second, _ := h.module.Enqueue(Request{URLs: []string{"https://youtu.be/b"}, Destination: h.dest})
	waitFor(t, func() bool { return h.state(t, first.ID) == JobRunning })
	if h.state(t, second.ID) != JobQueued {
		t.Fatal("com limite 1, o segundo deveria esperar na fila")
	}
	if h.module.Status().Health != modules.HealthBusy {
		t.Fatal("baixando, o estado deveria ser 'trabalhando'")
	}

	// Cancelar o que está na fila não espera nada.
	if err := h.module.Cancel(second.ID); err != nil {
		t.Fatal(err)
	}
	if h.state(t, second.ID) != JobCancelled {
		t.Fatal("o pedido da fila não foi cancelado")
	}
	close(gateA)
	waitFor(t, func() bool { return h.state(t, first.ID) == JobDone })
}

func TestRetryAndRemove(t *testing.T) {
	h := newHarness(t)
	h.start(t)
	job, _ := h.module.Enqueue(Request{URLs: []string{"https://youtu.be/falha"}, Destination: h.dest})
	waitFor(t, func() bool { return h.state(t, job.ID) == JobFailed })

	again, err := h.module.Retry(job.ID)
	if err != nil || again.ID == job.ID || again.Request.URLs[0] != "https://youtu.be/falha" {
		t.Fatalf("Retry = %+v, %v", again, err)
	}
	if err := h.module.Remove(job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.module.Job(job.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("o pedido removido continua no histórico")
	}
}

func TestHistorySurvivesRestartAndMarksInterrupted(t *testing.T) {
	h := newHarness(t)
	gate := h.hold("https://youtu.be/a")
	h.start(t)
	running, _ := h.module.Enqueue(Request{URLs: []string{"https://youtu.be/a"}, Destination: h.dest})
	waitFor(t, func() bool { return h.state(t, running.ID) == JobRunning })

	// Um app novo lendo o mesmo histórico, como depois de reiniciar o PC.
	restarted := h.newModule()
	job, err := restarted.Job(running.ID)
	if err != nil || job.State != JobInterrupted {
		t.Fatalf("depois de reiniciar: %+v, %v", job, err)
	}

	close(gate)
}

func TestJobRunningWhenTheAppClosesIsInterrupted(t *testing.T) {
	h := newHarness(t)
	gate := h.hold("https://youtu.be/a")
	ctx, closeApp := context.WithCancel(context.Background())
	h.module.Start(ctx)
	job, _ := h.module.Enqueue(Request{URLs: []string{"https://youtu.be/a"}, Destination: h.dest})
	waitFor(t, func() bool { return h.state(t, job.ID) == JobRunning })

	closeApp()
	close(gate)
	h.module.Wait()
	if state := h.state(t, job.ID); state != JobInterrupted {
		t.Fatalf("estado = %s, esperava interrompido", state)
	}
}

func TestHasFilesOnlyWithAFinishedFile(t *testing.T) {
	job := Job{Items: []*Item{{ID: "a", Skipped: true}, {ID: "b", Done: true}}}
	if job.HasFiles() {
		t.Fatal("item sem arquivo não conta")
	}
	job.Items = append(job.Items, &Item{ID: "c", Done: true, File: "/tmp/c.mp4"})
	if !job.HasFiles() {
		t.Fatal("o item c terminou com arquivo")
	}
}

func TestEnqueueValidation(t *testing.T) {
	h := newHarness(t)
	if _, err := h.module.Enqueue(Request{Destination: h.dest}); err == nil {
		t.Error("aceitou pedido sem links")
	}
	if _, err := h.module.Enqueue(Request{URLs: []string{"x"}, Destination: "relativa"}); err == nil {
		t.Error("aceitou pasta relativa")
	}
	if _, err := h.module.Enqueue(Request{URLs: []string{"x"}, Destination: h.dest, ExtraArgs: "--exec calc"}); err == nil {
		t.Error("aceitou uma opção que roda comandos")
	}
	if err := h.module.SavePreset(UserPreset{Name: "x", ExtraArgs: "--exec calc"}); err == nil {
		t.Error("salvou uma opção que roda comandos")
	}
	job, err := h.module.Enqueue(Request{URLs: []string{"x"}, Destination: filepath.Join(h.dest, "nova")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(job.Request.Destination); err != nil {
		t.Error("a pasta de destino não foi criada")
	}
}

func TestSplitURLs(t *testing.T) {
	got := SplitURLs("  https://a\n\nhttps://b https://a\r\n")
	if strings.Join(got, ",") != "https://a,https://b" {
		t.Fatalf("SplitURLs = %v", got)
	}
}

func TestPresets(t *testing.T) {
	h := newHarness(t)
	if err := h.module.SavePreset(UserPreset{Name: "Aulas", Preset: "video_720"}); err != nil {
		t.Fatal(err)
	}
	h.module.SavePreset(UserPreset{Name: "aulas", Preset: "audio_mp3"})
	h.module.SavePreset(UserPreset{Name: "Músicas", Preset: "audio_opus"})

	presets := h.module.Presets()
	if len(presets) != 2 || presets[0].Preset != "audio_mp3" {
		t.Fatalf("predefinições = %+v", presets)
	}
	if err := h.module.DeletePreset("MÚSICAS"); err != nil && !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := h.module.SavePreset(UserPreset{Name: "  "}); err == nil {
		t.Error("aceitou predefinição sem nome")
	}
}
