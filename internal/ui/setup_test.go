package ui

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/iagonca/Acervo/internal/install"
)

func TestSetupStartsAtTheMigrationStep(t *testing.T) {
	ta := newTestApp(t, false)
	w := ta.do("GET", "/setup", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/setup/migration" {
		t.Fatalf("GET /setup: %d %q", w.Code, w.Header().Get("Location"))
	}
	expectContains(t, ta.do("GET", "/setup/migration", nil), "Instalação antiga", `aria-current="step"`, `href="/setup/components"`)
	if w := ta.do("GET", "/setup/inexistente", nil); w.Code != http.StatusNotFound {
		t.Fatalf("etapa desconhecida: %d", w.Code)
	}
}

func TestSetupRedirectsHomeWhenCompleted(t *testing.T) {
	ta := newTestApp(t, true)
	if w := ta.do("GET", "/setup", nil); w.Header().Get("Location") != "/" {
		t.Fatalf("assistente concluído deveria levar ao início: %q", w.Header().Get("Location"))
	}
}

func TestSetupMigration(t *testing.T) {
	ta := newTestApp(t, false)
	expectContains(t, ta.do("GET", "/setup/migration", nil), "Nenhuma instalação antiga")

	ta.setup.legacy = install.Legacy{ProjectDir: `C:\Users\Paulo\HomiliasSync`}
	expectContains(t, ta.do("GET", "/setup/migration", nil), `C:\Users\Paulo\HomiliasSync`, "remove_task")
	w := ta.do("POST", "/setup/migration", url.Values{"remove_task": {"on"}})
	if !ta.setup.migrated || w.Header().Get("HX-Redirect") != "/setup/components" {
		t.Fatalf("migração: migrated=%v redirect=%q", ta.setup.migrated, w.Header().Get("HX-Redirect"))
	}
}

func TestSetupComponents(t *testing.T) {
	ta := newTestApp(t, false)
	ta.setup.snapshot = SetupSnapshot{Steps: []SetupStep{{Key: "ytdlp", Label: "yt-dlp", State: "pending"}}}
	expectContains(t, ta.do("GET", "/setup/components", nil), "yt-dlp", "Instalar")
	ta.do("POST", "/setup/components", nil)
	if !ta.setup.started {
		t.Fatal("a instalação não começou")
	}

	ta.setup.snapshot = SetupSnapshot{Running: true, Steps: []SetupStep{
		{Key: "ytdlp", Label: "yt-dlp", State: "running", Done: 5 << 20, Total: 10 << 20},
	}}
	expectContains(t, ta.do("GET", "/partials/setup/components", nil), "Instalando", `data-width="50.0"`)

	ta.setup.snapshot = SetupSnapshot{Finished: true, Steps: []SetupStep{
		{Key: "ytdlp", Label: "yt-dlp", State: "failed", Error: "sem internet"},
	}}
	expectContains(t, ta.do("GET", "/partials/setup/components", nil), "sem internet", "Tentar de novo")

	ta.setup.snapshot.Steps[0].State = "done"
	expectContains(t, ta.do("GET", "/partials/setup/components", nil), `href="/setup/destination"`)

	// Tudo já instalado de antes: segue sem precisar instalar.
	ta.setup.snapshot = SetupSnapshot{Steps: []SetupStep{{Key: "ytdlp", Label: "yt-dlp", State: "skipped"}}}
	expectContains(t, ta.do("GET", "/setup/components", nil), `href="/setup/destination"`)
}

func TestSetupSourceStepsChainToTheNextStep(t *testing.T) {
	ta := newTestApp(t, false)
	expectContains(t, ta.do("GET", "/setup/destination", nil), ta.folder, `value="/setup/playlist"`)
	expectContains(t, ta.do("GET", "/setup/playlist", nil), `value="/setup/anchor"`)
	expectContains(t, ta.do("GET", "/setup/anchor", nil), "Nada a fazer")
}

func TestSetupFinishSavesTheScheduleAndUnlocksTheApp(t *testing.T) {
	ta := newTestApp(t, false)
	expectContains(t, ta.do("GET", "/setup/schedule", nil), `value="07:00"`, "Concluir")
	w := ta.do("POST", "/setup/finish", url.Values{"time": {"05:45"}, "enabled": {"on"}})
	if w.Header().Get("HX-Redirect") != "/" {
		t.Fatalf("redirect = %q", w.Header().Get("HX-Redirect"))
	}
	cfg := ta.config.Get()
	if !cfg.SetupCompleted || cfg.Schedule.Time != "05:45" {
		t.Fatalf("config = %+v", cfg)
	}
}
