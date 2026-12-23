package upgrade

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/install"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/signing"
	"github.com/iagonca/Acervo/internal/update"
	"github.com/iagonca/Acervo/internal/update/updatetest"
)

type harness struct {
	manager *Manager
	server  *updatetest.Server
	store   *config.Store
	layout  paths.Layout
	private ed25519.PrivateKey
}

func newHarness(t *testing.T, version string) *harness {
	t.Helper()
	h := &harness{server: updatetest.New(t), layout: paths.Layout{Root: t.TempDir()}}
	h.store, _ = config.Open(h.layout.ConfigFile())
	client := func(owner, repo string) *update.Client {
		c := update.NewClient(owner, repo)
		c.BaseURL, c.HTTP = h.server.URL, h.server.Client()
		return c
	}
	public, private, _ := ed25519.GenerateKey(nil)
	h.private = private
	h.manager = New(Deps{
		AppKey: public, HTTP: h.server.Client(),
		Layout: h.layout, Config: h.store, Version: version, App: client(Owner, Repo),
		YtDlp: install.YtDlp{Dir: h.layout.YtDlpDir(), Releases: client("yt-dlp", "yt-dlp"),
			Verify: func([]byte, []byte) error { return nil },
			Check: func(_ context.Context, program string) (string, error) {
				data, err := os.ReadFile(program)
				if string(data) == "quebrado" {
					return "", errors.New("não rodou")
				}
				return string(data), err
			}},
	})
	return h
}

func (h *harness) publishYtDlp(tag, content string) {
	h.publishYtDlpAt(tag, content, time.Now().AddDate(0, -1, 0))
}

func (h *harness) publishYtDlpAt(tag, content string, when time.Time) {
	h.server.PublishAt("yt-dlp/yt-dlp", tag, when, map[string][]byte{"yt-dlp.exe": []byte(content),
		"SHA2-256SUMS": updatetest.Checksum("yt-dlp.exe", []byte(content)), "SHA2-256SUMS.sig": nil})
}

func (h *harness) publishApp(version string) {
	content := []byte("app " + version)
	sum := sha256.Sum256(content)
	h.server.Publish("iagonca/Acervo", "v"+version, map[string][]byte{"Acervo.exe": content,
		"Acervo.exe.sig": []byte(signing.Sign(h.private, version, hex.EncodeToString(sum[:])))})
}

func TestInstallsYtDlpWithoutAnyAppRelease(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	if err := h.manager.CheckAndApply(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := h.manager.Snapshot()
	if h.manager.YtDlpVersion() != "2026.12.12" || snapshot.Error != "" || h.store.Get().UpdateCheckedAt.IsZero() {
		t.Fatalf("yt-dlp %q, situação %+v", h.manager.YtDlpVersion(), snapshot)
	}
	if got := snapshot.Components[1]; got.Installed != "2026.12.12" || got.Latest != "2026.12.12" {
		t.Fatalf("na tela: %+v", got)
	}
	// Em dia, nada é baixado de novo.
	h.manager.CheckAndApply(context.Background())
	if count := h.server.Downloads("yt-dlp.exe"); count != 1 {
		t.Fatalf("baixou %d vezes", count)
	}
}

func TestOlderPublishedYtDlpIsIgnored(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.manager.CheckAndApply(context.Background())
	h.publishYtDlp("2026.11.02", "2026.11.02")
	if err := h.manager.CheckAndApply(context.Background()); err != nil || h.manager.YtDlpVersion() != "2026.12.12" {
		t.Fatalf("voltou para %q (%v)", h.manager.YtDlpVersion(), err)
	}
}

func TestBrokenYtDlpIsNotDownloadedEveryHour(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.11.02", "2026.11.02")
	h.manager.CheckAndApply(context.Background())
	h.publishYtDlp("2026.12.12", "quebrado")
	if err := h.manager.CheckAndApply(context.Background()); err == nil || !strings.Contains(h.manager.Snapshot().Error, "yt-dlp") {
		t.Fatalf("esperava a falha na tela: %v, %+v", err, h.manager.Snapshot())
	}
	if err := h.manager.CheckAndApply(context.Background()); err != nil {
		t.Fatalf("a versão recusada foi tentada de novo: %v", err)
	}
	if count := h.server.Downloads("yt-dlp.exe"); count != 2 || h.manager.YtDlpVersion() != "2026.11.02" {
		t.Fatalf("baixou %d vezes, em uso %q", count, h.manager.YtDlpVersion())
	}
}

func TestRejectedYtDlpIsTriedAgainWhenThereIsNoOther(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "quebrado")
	for range 2 {
		if err := h.manager.CheckAndApply(context.Background()); err == nil {
			t.Fatal("sem nenhum yt-dlp, a verificação não pode contar como feita")
		}
	}
	h.publishYtDlp("2026.12.12", "2026.12.12")
	if err := h.manager.CheckAndApply(context.Background()); err != nil || h.manager.YtDlpVersion() != "2026.12.12" {
		t.Fatalf("não instalou depois: %v", err)
	}
}

func TestDownloadFailureIsTriedAgain(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.server.Publish("yt-dlp/yt-dlp", "2026.12.12", nil)
	if err := h.manager.CheckAndApply(context.Background()); err == nil || !h.store.Get().UpdateCheckedAt.IsZero() {
		t.Fatalf("a verificação que falhou contou como feita: %v", err)
	}
	h.publishYtDlp("2026.12.12", "2026.12.12")
	if err := h.manager.CheckAndApply(context.Background()); err != nil || h.manager.YtDlpVersion() != "2026.12.12" {
		t.Fatalf("não instalou na segunda tentativa: %v", err)
	}
}

func TestInstallYtDlpDoesNotRepeatWhatIsDone(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	for range 2 {
		if err := h.manager.InstallYtDlp(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}
	if count := h.server.Downloads("yt-dlp.exe"); count != 1 {
		t.Fatalf("baixou %d vezes", count)
	}
}

func TestAppUpdateIsStagedForRestart(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.publishApp("0.2.0")
	if err := h.manager.CheckAndApply(context.Background()); err != nil {
		t.Fatal(err)
	}
	staged, err := os.ReadFile(h.layout.Executable() + ".new")
	if err != nil || string(staged) != "app 0.2.0" || h.manager.Snapshot().PendingRestart != "0.2.0" {
		t.Fatalf("baixado = %q (%v), situação = %+v", staged, err, h.manager.Snapshot())
	}
	// Depois de o PC reiniciar, o app continua sabendo do .new.
	restarted := New(Deps{Layout: h.layout, Version: "0.1.0"})
	if restarted.Snapshot().PendingRestart != "0.2.0" {
		t.Fatal("a versão baixada se perdeu ao reiniciar")
	}
}

func TestTamperedAppUpdateIsDroppedOnRestart(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.publishApp("0.2.0")
	h.manager.CheckAndApply(context.Background())
	os.WriteFile(h.layout.Executable()+".new", []byte("falso"), 0o755)
	if err := h.manager.Restart(context.Background(), "--x"); err == nil || h.manager.Snapshot().PendingRestart != "" {
		t.Fatalf("trocou por um arquivo adulterado: %v, %+v", err, h.manager.Snapshot())
	}
	// A verificação seguinte baixa o verdadeiro.
	h.manager.CheckAndApply(context.Background())
	if h.manager.Snapshot().PendingRestart != "0.2.0" {
		t.Fatal("não baixou de novo")
	}
}

func TestRestartWaitsForARunningDownload(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.publishApp("0.2.0")
	h.manager.CheckAndApply(context.Background())
	os.WriteFile(h.layout.Executable(), []byte("atual"), 0o755)
	h.manager.checking.Lock()
	defer h.manager.checking.Unlock()
	if err := h.manager.Restart(context.Background(), "--x"); err == nil {
		t.Fatal("trocou durante uma verificação")
	}
	if data, _ := os.ReadFile(h.layout.Executable()); string(data) != "atual" || h.manager.Snapshot().PendingRestart != "0.2.0" {
		t.Fatal("a versão atual ou a que espera foi mexida")
	}
}

func TestRefusedDownloadReplacesThePendingOne(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.publishApp("0.2.0")
	h.manager.CheckAndApply(context.Background())
	h.server.Publish("iagonca/Acervo", "v0.3.0", map[string][]byte{"Acervo.exe": []byte("falso"), "Acervo.exe.sig": []byte("falsa")})
	if err := h.manager.CheckAndApply(context.Background()); err == nil || h.manager.Snapshot().PendingRestart != "" {
		t.Fatalf("a tela ainda oferece uma versão que não está mais em disco: %v, %+v", err, h.manager.Snapshot())
	}
}

func TestNewYtDlpWaitsUnlessTheCurrentOneBreaks(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.01", "2026.12.01")
	h.publishYtDlpAt("2026.12.22", "2026.12.22", time.Now().Add(-time.Hour))
	if err := h.manager.CheckAndApply(context.Background()); err != nil || h.manager.YtDlpVersion() != "2026.12.01" {
		t.Fatalf("em uso %q, %v", h.manager.YtDlpVersion(), err)
	}
	fail := func(times int) {
		for range times {
			h.manager.YtDlpFailed(context.Background())
		}
	}
	// Um download bom no meio mostra que ele ainda funciona.
	fail(ytdlpMaxFailures - 1)
	h.manager.YtDlpWorked()
	fail(ytdlpMaxFailures - 1)
	if h.manager.YtDlpVersion() != "2026.12.01" {
		t.Fatal("falhas isoladas dispensaram a espera")
	}
	fail(1)
	if h.manager.YtDlpVersion() != "2026.12.22" {
		t.Fatal("as falhas seguidas não anteciparam a versão nova")
	}
	// Falhas em série não viram uma consulta cada.
	before := len(h.server.Requests())
	h.manager.YtDlpFailed(context.Background())
	if len(h.server.Requests()) != before {
		t.Fatal("consultou de novo logo em seguida")
	}
	// A verificação normal não volta para a mais antiga.
	h.manager.CheckAndApply(context.Background())
	if h.manager.YtDlpVersion() != "2026.12.22" {
		t.Fatal("voltou para a versão anterior")
	}
}

func TestPinnedToolIsInstalledAndReplacesTheOld(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	file, _ := writer.Create("pasta/deno.exe")
	file.Write([]byte("novo"))
	writer.Close()
	sum := sha256.Sum256(archive.Bytes())

	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.server.Publish("denoland/deno", "v2.0.0", map[string][]byte{"deno.zip": archive.Bytes()})
	tool := install.Tool{Name: "deno", Version: "2.0.0", URL: h.server.URL + "/denoland/deno/v2.0.0/deno.zip",
		SHA256: strings.Repeat("0", 64), Files: []string{"deno.exe"}}
	h.manager.deps.Tools = []install.Tool{tool}
	// Onde as primeiras versões do app o deixavam.
	old := filepath.Join(h.layout.ToolsDir(), "deno")
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "deno.exe"), []byte("velho"), 0o755)

	if err := h.manager.CheckAndApply(context.Background()); err == nil || tool.Locate(h.layout.ToolsDir()) != old {
		t.Fatalf("com o hash errado, devia seguir com o antigo: %v", err)
	}
	tool.SHA256 = hex.EncodeToString(sum[:])
	h.manager.deps.Tools = []install.Tool{tool}
	if err := h.manager.CheckAndApply(context.Background()); err != nil {
		t.Fatal(err)
	}
	dir := tool.Locate(h.layout.ToolsDir())
	if data, _ := os.ReadFile(filepath.Join(dir, "deno.exe")); string(data) != "novo" {
		t.Fatalf("em uso: %q em %s", data, dir)
	}
	if left, _ := os.ReadDir(old); len(left) != 1 || left[0].Name() != "2.0.0" {
		t.Fatalf("sobrou %v", left)
	}
	if got := h.manager.Snapshot().Components[2]; got.Installed != "2.0.0" {
		t.Fatalf("na tela: %+v", got)
	}
}

func TestOlderAppVersionIsIgnored(t *testing.T) {
	h := newHarness(t, "0.3.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.publishApp("0.2.0")
	if err := h.manager.CheckAndApply(context.Background()); err != nil || h.manager.Snapshot().PendingRestart != "" {
		t.Fatalf("voltaria para uma versão antiga: %v", err)
	}
}

func TestMissingYtDlpIsInstalledRightAway(t *testing.T) {
	h := newHarness(t, "0.1.0")
	h.publishYtDlp("2026.12.12", "2026.12.12")
	h.store.Update(func(c *config.Config) { c.SetupCompleted, c.UpdateCheckedAt = true, time.Now() })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.manager.Run(ctx, time.Hour); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for h.manager.YtDlpVersion() == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	if h.manager.YtDlpVersion() == "" {
		t.Fatal("quem veio da versão em Python ficaria sem o yt-dlp até a próxima semana")
	}
}

func TestDisabledInDevelopment(t *testing.T) {
	h := newHarness(t, "dev")
	if err := h.manager.CheckAndApply(context.Background()); err != nil || !h.manager.Snapshot().Disabled {
		t.Fatalf("situação = %+v (%v)", h.manager.Snapshot(), err)
	}
	if len(h.server.Requests()) != 0 {
		t.Fatal("procurou atualizações em desenvolvimento")
	}
}

func TestNextCheckDelay(t *testing.T) {
	now := time.Date(2026, 10, 5, 9, 0, 0, 0, time.Local)
	for _, c := range []struct {
		name        string
		lastSuccess time.Time
		want        time.Duration
	}{
		{"nunca verificou", time.Time{}, time.Minute},
		{"verificou ontem", now.Add(-24 * time.Hour), 6 * 24 * time.Hour},
		{"verificou há 10 dias", now.Add(-10 * 24 * time.Hour), time.Minute},
		{"verificou há quase 7 dias", now.Add(-CheckInterval + 30*time.Second), time.Minute},
	} {
		if got := NextCheckDelay(c.lastSuccess, now, time.Minute); got != c.want {
			t.Errorf("%s: %v, queria %v", c.name, got, c.want)
		}
	}
}
