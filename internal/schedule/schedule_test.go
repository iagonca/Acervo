package schedule

import (
	"context"
	"testing"
	"time"
)

var seven = DailyTime{Hour: 7, Minute: 0}

func at(day, hour, minute int) time.Time {
	return time.Date(2026, 9, day, hour, minute, 0, 0, time.Local)
}

func TestParseDailyTime(t *testing.T) {
	valid := map[string]DailyTime{"07:00": seven, "23:59": {23, 59}, "00:05": {0, 5}}
	for text, expected := range valid {
		got, err := ParseDailyTime(text)
		if err != nil || got != expected {
			t.Errorf("ParseDailyTime(%q) = %v, %v", text, got, err)
		}
	}
	for _, text := range []string{"24:00", "7:00", "07:60", "sete", "", "07:00:00"} {
		if _, err := ParseDailyTime(text); err == nil {
			t.Errorf("ParseDailyTime(%q) deveria falhar", text)
		}
	}
}

func TestIsDue(t *testing.T) {
	cases := []struct {
		name    string
		now     time.Time
		lastRun time.Time
		due     bool
	}{
		{"antes do horário", at(29, 6, 59), at(28, 7, 0), false},
		{"no horário exato", at(29, 7, 0), at(28, 7, 0), true},
		{"depois, sem ter rodado hoje", at(29, 15, 0), at(28, 7, 1), true},
		{"já rodou hoje depois do horário", at(29, 15, 0), at(29, 7, 1), false},
		{"PC ficou desligado vários dias", at(29, 9, 0), at(20, 7, 0), true},
		{"nunca rodou", at(29, 8, 0), time.Time{}, true},
		{"rodou manualmente antes do horário", at(29, 7, 30), at(29, 6, 0), true},
	}
	for _, c := range cases {
		if got := IsDue(c.now, c.lastRun, seven); got != c.due {
			t.Errorf("%s: IsDue = %v, esperado %v", c.name, got, c.due)
		}
	}
}

func TestNextRun(t *testing.T) {
	if got := NextRun(at(29, 6, 0), at(28, 7, 0), seven); !got.Equal(at(29, 7, 0)) {
		t.Errorf("antes do horário: %v", got)
	}
	if got := NextRun(at(29, 8, 0), at(29, 7, 0), seven); !got.Equal(at(30, 7, 0)) {
		t.Errorf("depois de rodar hoje: %v", got)
	}
	if got := NextRun(at(29, 8, 0), at(28, 7, 0), seven); !got.Equal(at(29, 8, 0)) {
		t.Errorf("atrasado: deveria ser agora, veio %v", got)
	}
}

func TestSchedulerTriggersOnceWhenDueAndRespectsDisabled(t *testing.T) {
	now := at(29, 6, 58)
	lastRun := at(28, 7, 0)
	enabled := true
	triggers := 0

	s := &Scheduler{
		Enabled: func() bool { return enabled },
		Time:    func() DailyTime { return seven },
		LastRun: func() time.Time { return lastRun },
		Trigger: func() { triggers++; lastRun = now },
		Now:     func() time.Time { return now },
	}

	s.check() // 06:58, ainda não
	for _, minute := range []int{0, 1} {
		now = at(29, 7, minute) // 07:00 dispara; 07:01 já rodou hoje
		s.check()
	}
	enabled = false
	lastRun = at(28, 7, 0)
	now = at(29, 7, 2)
	s.check() // desligado: não dispara mesmo atrasado

	if triggers != 1 {
		t.Fatalf("esperava 1 disparo, houve %d", triggers)
	}
}

func TestRunChecksImmediatelyOnEveryTickAndStopsWithContext(t *testing.T) {
	triggered := make(chan struct{}, 10)
	s := &Scheduler{
		Time:    func() DailyTime { return seven },
		LastRun: func() time.Time { return time.Time{} },
		Trigger: func() { triggered <- struct{}{} },
		Now:     func() time.Time { return at(29, 8, 0) },
	}

	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx, ticks); close(done) }()

	<-triggered // a conferência imediata, ao iniciar
	ticks <- time.Now()
	<-triggered // e uma a cada tique
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run não parou ao cancelar o contexto")
	}
}
