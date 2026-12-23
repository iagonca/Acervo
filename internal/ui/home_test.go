package ui

import (
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/homilies"
	homiliesmodule "github.com/iagonca/Acervo/internal/modules/homilies"
)

func TestHeadlineShowsTheMostImportantProblem(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	today, lastWeek := "2026-12-23T07:00:05", "2026-12-16T07:00:05"
	failed := &homiliesmodule.Run{Failed: true, Error: "sem internet"}
	for name, c := range map[string]struct {
		snapshot   homiliesmodule.Snapshot
		scheduled  bool
		tone, text string
	}{
		"em dia":           {homiliesmodule.Snapshot{Status: &homilies.Status{LastRun: today}}, true, "ok", "As homilias estão em dia"},
		"parada":           {homiliesmodule.Snapshot{Status: &homilies.Status{LastRun: lastWeek}}, true, "warning", "As homilias não sincronizam há alguns dias"},
		"manual":           {homiliesmodule.Snapshot{Status: &homilies.Status{LastRun: lastWeek}}, false, "ok", "As homilias estão em dia"},
		"nunca":            {homiliesmodule.Snapshot{Status: &homilies.Status{}}, true, "warning", "Nenhuma sincronização ainda"},
		"pendentes":        {homiliesmodule.Snapshot{Status: &homilies.Status{LastRun: today, Pending: 2}}, true, "warning", "2 homilias não puderam ser baixadas"},
		"falhou":           {homiliesmodule.Snapshot{Status: &homilies.Status{LastRun: today, Pending: 2}, LastRun: failed}, true, "error", "A última sincronização falhou"},
		"sem ancoragem":    {homiliesmodule.Snapshot{Status: &homilies.Status{NeedsAnchor: true}, LastRun: failed}, true, "warning", "Falta indicar o ponto de partida"},
		"pasta ilegível":   {homiliesmodule.Snapshot{StatusError: "não existe"}, true, "error", "Não foi possível ler as homilias"},
		"ainda carregando": {homiliesmodule.Snapshot{}, true, "busy", "Lendo a pasta das homilias…"},
		"sincronizando":    {homiliesmodule.Snapshot{Running: true, LastRun: failed}, true, "busy", "Sincronizando as homilias…"},
	} {
		if got := homiliesHeadline(c.snapshot, c.scheduled, now); got.Tone != c.tone || got.Text != c.text {
			t.Errorf("%s: %s, %q", name, got.Tone, got.Text)
		}
	}
}

func TestHomilySubject(t *testing.T) {
	const day = "terça-feira da 4ª semana (SA)"
	for title, want := range map[string]string{
		"Homilia 3af 4 SA - O sim de Maria":        "O sim de Maria",
		"Homilia 3af 4 SA - Fé - e obras":          "Fé - e obras",
		"13ª STC – Terça-feira - 01/07 – ABANDONO": "13ª STC – Terça-feira - 01/07 – ABANDONO",
	} {
		if got := homilySubject(title, day); got != want {
			t.Errorf("%q virou %q", title, got)
		}
	}
	if got := homilySubject("Homilia de Natal - Missa do Galo", ""); got != "Homilia de Natal - Missa do Galo" {
		t.Errorf("sem dia reconhecido, o título fica inteiro: %q", got)
	}
	if got := formatLiturgicalDay(day); got != "terça-feira da 4ª semana do Advento" {
		t.Errorf("dia = %q", got)
	}
}
