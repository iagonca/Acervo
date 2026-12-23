package homilies

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/homilies"
	"github.com/iagonca/Acervo/internal/modules"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// fakeYouTube lista os vídeos dados. A listagem fica presa até release ser
// fechado, para os testes observarem a sincronização rodando.
type fakeYouTube struct {
	entries []ytdlp.Entry
	release chan struct{}
	listErr error
	// failures são os vídeos cujo download falha.
	failures map[string]bool
	lists    atomic.Int32
}

func (f *fakeYouTube) ListPlaylist(ctx context.Context, _ string) (ytdlp.Playlist, error) {
	f.lists.Add(1)
	select {
	case <-f.release:
	case <-ctx.Done():
		return ytdlp.Playlist{}, ctx.Err()
	}
	return ytdlp.Playlist{Declared: len(f.entries), Entries: f.entries}, f.listErr
}

func (f *fakeYouTube) FetchVideo(_ context.Context, url string) (ytdlp.Video, error) {
	return ytdlp.Video{Title: "Título " + url[strings.LastIndex(url, "=")+1:]}, nil
}

func (f *fakeYouTube) DownloadFile(_ context.Context, request ytdlp.FileRequest) (string, error) {
	videoID := request.URL[strings.LastIndex(request.URL, "=")+1:]
	if f.failures[videoID] {
		return "", &ytdlp.Error{Message: "HTTP Error 403"}
	}
	path := filepath.Join(request.Directory, strings.NewReplacer("%(title)s", videoID, "%(ext)s", "mp4").Replace(request.Template))
	return path, os.WriteFile(path, []byte("video"), 0o644)
}

type harness struct {
	module     *Module
	youtube    *fakeYouTube
	store      *config.Store
	folder     string
	configFile string
	notices    chan string
}

func newHarness(t *testing.T, entries ...ytdlp.Entry) *harness {
	t.Helper()
	root := t.TempDir()
	store, _ := config.Open(filepath.Join(root, config.FileName))
	h := &harness{
		store: store, folder: filepath.Join(root, "Homilias"), configFile: filepath.Join(root, "homilias.json"),
		youtube: &fakeYouTube{entries: entries, release: make(chan struct{}), failures: map[string]bool{}},
		notices: make(chan string, 10),
	}
	service := homilies.New(h.youtube, h.configFile, filepath.Join(root, "dados"))
	if err := service.SetDestination(h.folder); err != nil {
		t.Fatal(err)
	}
	h.module = New(Deps{
		Service: service,
		Config:  store,
		Notify:  func(title, message string) { h.notices <- title + ": " + message },
		Now:     func() time.Time { return time.Date(2026, 9, 29, 7, 0, 0, 0, time.Local) },
	})
	// Roda antes da limpeza das pastas temporárias (as limpezas são LIFO).
	t.Cleanup(func() {
		h.module.CancelSync()
		h.module.Wait()
	})
	return h
}

func (h *harness) sync(t *testing.T, scheduled bool, forced ...string) Run {
	t.Helper()
	if err := h.module.StartSync(context.Background(), scheduled, forced); err != nil {
		t.Fatal(err)
	}
	h.module.Wait()
	return *h.module.Snapshot().LastRun
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condição não atingida a tempo")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSyncRunsOnceAtATimeAndRecordsTheRun(t *testing.T) {
	h := newHarness(t, ytdlp.Entry{ID: "a", Title: "A"})
	ctx := context.Background()
	if err := h.module.StartSync(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.module.StartSync(ctx, false, nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("segunda sincronização deveria esperar, veio %v", err)
	}
	if h.module.Status().Health != modules.HealthBusy {
		t.Fatal("rodando, o estado deveria ser 'trabalhando'")
	}
	if err := h.module.Retry("abc"); !errors.Is(err, ErrBusy) {
		t.Fatalf("ação que grava no estado deveria esperar, veio %v", err)
	}
	close(h.youtube.release)
	h.module.Wait()

	snapshot := h.module.Snapshot()
	if len(snapshot.Log) == 0 || !strings.Contains(snapshot.Log[0], "Playlist com 1 vídeos") {
		t.Fatalf("log = %v", snapshot.Log)
	}
	if run := snapshot.LastRun; run == nil || !run.Scheduled || run.Failed || run.Error != "" {
		t.Fatalf("última execução = %+v", run)
	}
	if h.store.Get().LastScheduledRun.IsZero() {
		t.Fatal("a sincronização concluída não foi registrada na configuração")
	}
	if status := h.module.Status(); status.Health != modules.HealthIdle || status.Summary != "Última homilia: 0001" {
		t.Fatalf("estado = %+v", status)
	}
	if notice := <-h.notices; !strings.Contains(notice, "1 nova(s)") {
		t.Fatalf("aviso = %q", notice)
	}
}

func TestNothingNewDoesNotNotify(t *testing.T) {
	h := newHarness(t)
	close(h.youtube.release)
	h.sync(t, false)
	if len(h.notices) != 0 {
		t.Fatalf("avisou sem novidade: %q", <-h.notices)
	}
}

func TestNotificationsCanBeTurnedOff(t *testing.T) {
	h := newHarness(t, ytdlp.Entry{ID: "a"})
	data, _ := os.ReadFile(h.configFile)
	changed := strings.Replace(string(data), `"windows_notifications": true`, `"windows_notifications": false`, 1)
	if changed == string(data) {
		t.Fatal("a configuração não tem a chave dos avisos")
	}
	os.WriteFile(h.configFile, []byte(changed), 0o644)
	close(h.youtube.release)
	h.sync(t, false)
	if len(h.notices) != 0 {
		t.Fatalf("avisou com os avisos desligados: %q", <-h.notices)
	}
}

func TestDownloadNowForcesTheVideo(t *testing.T) {
	h := newHarness(t, ytdlp.Entry{ID: "-a"}, ytdlp.Entry{ID: "b"})
	close(h.youtube.release)
	if err := h.module.Ignore("-a"); err != nil {
		t.Fatal(err)
	}
	h.sync(t, false, "-a")
	library, err := h.module.Library()
	if err != nil {
		t.Fatal(err)
	}
	var downloaded []string
	for _, item := range library.Items {
		if item.Status == homilies.ItemDownloaded {
			downloaded = append(downloaded, item.ID)
		}
	}
	slices.Sort(downloaded)
	if !slices.Equal(downloaded, []string{"-a", "b"}) {
		t.Fatalf("baixados = %v", downloaded)
	}
}

func TestSyncCancelledByThePersonCountsAsTheDailyRun(t *testing.T) {
	h := newHarness(t)
	if err := h.module.StartSync(context.Background(), true, nil); err != nil {
		t.Fatal(err)
	}
	h.module.CancelSync()
	h.module.Wait()
	// Sem o registro, o agendador a dispararia de novo no minuto seguinte.
	if h.store.Get().LastScheduledRun.IsZero() {
		t.Fatal("a sincronização interrompida pela pessoa deveria contar como a do dia")
	}
	if run := h.module.Snapshot().LastRun; run.Failed || run.Error != "interrompida" {
		t.Fatalf("a interrupção pedida pela pessoa não é falha: %+v", run)
	}
}

func TestClosingTheAppInterruptsAManualSyncWithoutRecordingIt(t *testing.T) {
	h := newHarness(t)
	appCtx, closeApp := context.WithCancel(context.Background())
	h.module.Start(appCtx)
	// Como a tela e a bandeja fazem: o contexto do pedido não acompanha o app.
	if err := h.module.StartSync(context.WithoutCancel(appCtx), true, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return h.youtube.lists.Load() == 1 })
	closeApp()
	h.module.Wait()
	if !h.store.Get().LastScheduledRun.IsZero() {
		t.Fatal("a sincronização interrompida pelo fechamento do app não pode contar como a do dia")
	}
	if run := h.module.Snapshot().LastRun; run.Failed || !strings.Contains(run.Error, "app fechou") {
		t.Fatalf("última execução = %+v", run)
	}
}

func TestFailedSyncCountsAndShowsTheReason(t *testing.T) {
	h := newHarness(t)
	h.youtube.listErr = &ytdlp.Error{Message: "sem internet"}
	close(h.youtube.release)
	run := h.sync(t, true)
	if !run.Failed || run.Error != "sem internet" || h.module.Status().Health != modules.HealthError {
		t.Fatalf("execução = %+v, estado = %+v", run, h.module.Status())
	}
	if h.store.Get().LastScheduledRun.IsZero() || !h.module.retryDue() {
		t.Fatal("a sincronização que falhou no meio conta como a do dia")
	}
	if notice := <-h.notices; !strings.Contains(notice, "sem internet") {
		t.Fatalf("aviso = %q", notice)
	}
}

func TestSyncThatDoesNotStartHoldsOnlyTheScheduler(t *testing.T) {
	for _, scheduled := range []bool{false, true} {
		h := newHarness(t)
		os.WriteFile(h.configFile, []byte("{"), 0o644)
		run := h.sync(t, scheduled)
		if !run.Failed || run.Error == "" || !h.store.Get().LastScheduledRun.IsZero() {
			t.Fatalf("uma sincronização que nem começou não pode contar como a do dia: %+v", run)
		}
		if h.module.retryDue() == scheduled {
			t.Fatalf("agendada=%v: retryDue = %v", scheduled, h.module.retryDue())
		}
	}
}

func TestNextRunWaitsForTheRetry(t *testing.T) {
	h := newHarness(t)
	retry := time.Now().Add(48 * time.Hour)
	h.module.mu.Lock()
	h.module.retryAt = retry
	h.module.mu.Unlock()
	if !h.module.NextRun().Equal(retry) {
		t.Fatalf("próxima = %v, esperava %v", h.module.NextRun(), retry)
	}
}

func TestWarningWhenThereIsSomethingToLookAt(t *testing.T) {
	h := newHarness(t, ytdlp.Entry{ID: "a"})
	h.youtube.failures["a"] = true
	close(h.youtube.release)
	h.sync(t, false)
	if h.module.Status().Health != modules.HealthWarning {
		t.Fatal("com pendências, o estado deveria ser 'atenção'")
	}
}

func TestUnreadableConfigShowsTheErrorOnScreen(t *testing.T) {
	h := newHarness(t)
	os.WriteFile(h.configFile, []byte("{"), 0o644)
	h.module.RefreshStatus()
	if h.module.Snapshot().StatusError == "" || h.module.Status().Health != modules.HealthWarning {
		t.Fatalf("esperava atenção e o erro na tela: %+v", h.module.Snapshot())
	}
}

func TestActionsReturnTheErrorAndRefreshTheStatus(t *testing.T) {
	h := newHarness(t)
	if err := h.module.SetManualNumber("abc", "1558a"); err != nil {
		t.Fatal(err)
	}
	if err := h.module.SetManualNumber("abc", "15-58"); err == nil || !strings.Contains(err.Error(), "Número inválido") {
		t.Fatalf("esperava a recusa do número, veio %v", err)
	}
	if err := h.module.Ignore("abc"); err != nil {
		t.Fatal(err)
	}
	if status := h.module.Snapshot().Status; status == nil || status.Ignored != 1 {
		t.Fatalf("a situação não foi relida: %+v", status)
	}
}

func TestSchedulerWaitsForTheSetupAndTheTools(t *testing.T) {
	missing := errors.New("falta o yt-dlp")
	for _, c := range []struct {
		setupCompleted bool
		ready          error
	}{{false, nil}, {true, missing}} {
		h := newHarness(t)
		close(h.youtube.release)
		h.module.deps.Ready = func() error { return c.ready }
		h.store.Update(func(cfg *config.Config) { cfg.SetupCompleted = c.setupCompleted })
		ctx, cancel := context.WithCancel(context.Background())
		h.module.Start(ctx)
		time.Sleep(50 * time.Millisecond)
		cancel()
		if h.module.Snapshot().LastRun != nil {
			t.Fatalf("%+v: sincronizou antes da hora", c)
		}
		if c.ready != nil && !errors.Is(h.module.StartSync(context.Background(), false, nil), missing) {
			t.Fatal("a sincronização manual deveria dizer o que falta")
		}
	}
}

func TestSchedulerTriggersSyncWhenDue(t *testing.T) {
	h := newHarness(t)
	close(h.youtube.release)
	h.store.Update(func(c *config.Config) { c.SetupCompleted = true })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Às 07:00, sem sincronização registrada: o agendador dispara na hora.
	h.module.Start(ctx)
	waitFor(t, func() bool { return !h.store.Get().LastScheduledRun.IsZero() })
}
