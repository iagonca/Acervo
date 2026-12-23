// Package schedule decide quando disparar a sincronização diária.
//
// A regra é uma só: dispara quando já passou do horário de hoje e a última
// execução foi antes desse horário. Ela cobre o dia normal e também o PC que
// estava desligado no horário, que sincroniza assim que ligar, sem precisar de
// um caso separado.
//
// O relógio é conferido por um tique de um minuto, e não por um temporizador
// longo até o próximo horário. Um temporizador de horas atrasa quando o PC
// suspende ou hiberna; o tique só depende da hora atual.
package schedule

import (
	"context"
	"fmt"
	"time"
)

// DailyTime é um horário do dia, sem data.
type DailyTime struct {
	Hour   int
	Minute int
}

// ParseDailyTime lê "HH:MM".
func ParseDailyTime(text string) (DailyTime, error) {
	var hour, minute int
	if _, err := fmt.Sscanf(text, "%d:%d", &hour, &minute); err != nil ||
		hour < 0 || hour > 23 || minute < 0 || minute > 59 || len(text) != 5 {
		return DailyTime{}, fmt.Errorf("horário inválido %q: use HH:MM, de 00:00 a 23:59", text)
	}
	return DailyTime{Hour: hour, Minute: minute}, nil
}

// String devolve "HH:MM".
func (d DailyTime) String() string {
	return fmt.Sprintf("%02d:%02d", d.Hour, d.Minute)
}

// On devolve o instante desse horário na data de day, no fuso de day.
func (d DailyTime) On(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), d.Hour, d.Minute, 0, 0, day.Location())
}

// IsDue diz se a sincronização deve rodar agora.
func IsDue(now, lastRun time.Time, at DailyTime) bool {
	today := at.On(now)
	return !now.Before(today) && lastRun.Before(today)
}

// NextRun é o próximo disparo previsto, para mostrar na tela.
func NextRun(now, lastRun time.Time, at DailyTime) time.Time {
	if IsDue(now, lastRun, at) {
		return now
	}
	today := at.On(now)
	if now.Before(today) {
		return today
	}
	return at.On(now.AddDate(0, 0, 1))
}

// Scheduler confere o horário a cada tique e chama Trigger quando for a hora.
//
// Time e LastRun são funções porque a pessoa pode mudar o horário pela tela
// e a última execução muda a cada sincronização: o agendador sempre lê o
// valor atual. Trigger não deve bloquear; quem garante uma sincronização por
// vez é quem a executa.
type Scheduler struct {
	Enabled func() bool
	Time    func() DailyTime
	LastRun func() time.Time
	Trigger func()
	Now     func() time.Time
}

// Run confere na hora e a cada valor recebido de ticks, até ctx acabar.
func (s *Scheduler) Run(ctx context.Context, ticks <-chan time.Time) {
	s.check()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			s.check()
		}
	}
}

func (s *Scheduler) check() {
	if s.Enabled != nil && !s.Enabled() {
		return
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	if IsDue(now(), s.LastRun(), s.Time()) {
		s.Trigger()
	}
}
