package ui

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsPage(t *testing.T) {
	ta := newTestApp(t, true)
	expectContains(t, ta.do("GET", "/settings", nil), "Sincronização das homilias", `value="07:00"`,
		"Downloads ao mesmo tempo", `<option value="2" selected>`,
		"Atualizações", "Desinstalar")
	// A pasta padrão pode ficar vazia (usa Downloads): o campo não é obrigatório.
	body := ta.do("GET", "/settings", nil).Body.String()
	start := strings.Index(body, `id="default_destination"`)
	if field := body[start : start+strings.Index(body[start:], ">")]; strings.Contains(field, "required") {
		t.Fatalf("pasta padrão marcada como obrigatória: %s", field)
	}
}

func TestSaveScheduleValidatesTheTime(t *testing.T) {
	ta := newTestApp(t, true)
	expectContains(t, ta.do("POST", "/settings/schedule", url.Values{"time": {"06:30"}, "enabled": {"on"}}), "Horário salvo")
	if cfg := ta.config.Get(); cfg.Schedule.Time != "06:30" || !cfg.Schedule.Enabled {
		t.Fatalf("horário não salvo: %+v", cfg.Schedule)
	}
	expectContains(t, ta.do("POST", "/settings/schedule", url.Values{"time": {"25:00"}}), "horário inválido")
	ta.do("POST", "/settings/schedule", url.Values{"time": {"06:30"}})
	if ta.config.Get().Schedule.Enabled {
		t.Fatal("desmarcar deveria desligar a sincronização automática")
	}
}

func TestSaveDownloaderSettings(t *testing.T) {
	ta := newTestApp(t, true)
	destination := filepath.Join(ta.layout.Root, "Videos")
	expectContains(t, ta.do("POST", "/settings/downloader", url.Values{"default_destination": {destination}, "concurrency": {"3"}}), "salvas")
	if cfg := ta.config.Get(); cfg.Downloader.DefaultDestination != destination || cfg.Downloader.Concurrency != 3 {
		t.Fatalf("preferências = %+v", cfg.Downloader)
	}
	expectContains(t, ta.do("POST", "/settings/downloader", url.Values{"default_destination": {"relativa"}, "concurrency": {"2"}}), "caminho completo")
	expectContains(t, ta.do("POST", "/settings/downloader", url.Values{"concurrency": {"9"}}), "de 1 a 5")
}

func TestUninstallRequiresTypedConfirmation(t *testing.T) {
	ta := newTestApp(t, true)
	called := false
	ta.app.Uninstall = func() error { called = true; return nil }
	expectContains(t, ta.do("POST", "/settings/uninstall", url.Values{"confirm": {"sim"}}), "digite DESINSTALAR")
	if called {
		t.Fatal("desinstalou sem a confirmação digitada")
	}
	expectContains(t, ta.do("POST", "/settings/uninstall", url.Values{"confirm": {"DESINSTALAR"}}), "desinstalado")
	if !called {
		t.Fatal("não desinstalou com a confirmação")
	}
}
