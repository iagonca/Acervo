package modules

import (
	"testing"

	"github.com/iagonca/Acervo/internal/tray"
)

func TestCombinePicksTheMostImportantHealth(t *testing.T) {
	cases := []struct {
		health   []Health
		expected Health
	}{
		{[]Health{HealthIdle, HealthIdle}, HealthIdle},
		{[]Health{HealthIdle, HealthWarning}, HealthWarning},
		{[]Health{HealthWarning, HealthBusy}, HealthBusy},
		{[]Health{HealthBusy, HealthError}, HealthError},
		{nil, HealthIdle},
	}
	for _, c := range cases {
		var statuses []Status
		for _, h := range c.health {
			statuses = append(statuses, Status{Health: h})
		}
		if got := Combine(statuses...).Health; got != c.expected {
			t.Errorf("Combine(%v) = %v, esperado %v", c.health, got, c.expected)
		}
	}
}

func TestCombineJoinsSummaries(t *testing.T) {
	got := Combine(Status{Summary: "Última: 1563"}, Status{}, Status{Summary: "2 downloads"})
	if got.Summary != "Última: 1563 · 2 downloads" {
		t.Fatalf("resumo = %q", got.Summary)
	}
}

func TestTrayState(t *testing.T) {
	if HealthError.TrayState() != tray.StateError || HealthIdle.TrayState() != tray.StateIdle {
		t.Fatal("tradução para o ícone errada")
	}
}
