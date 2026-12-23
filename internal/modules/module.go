// Package modules define o que cada função do app (homilias, downloads e as
// que vierem) oferece ao resto: itens de menu, um estado para o ícone da
// bandeja e tarefas em segundo plano. As telas de cada módulo entram pela
// interface web, que monta as rotas de quem as oferecer.
package modules

import (
	"context"
	"strings"

	"github.com/iagonca/Acervo/internal/tray"
)

// Health é o estado de um módulo, na ordem em que aparece no ícone.
type Health int

const (
	HealthIdle Health = iota
	HealthWarning
	HealthBusy
	HealthError
)

// Status resume um módulo para a bandeja e para a tela inicial.
type Status struct {
	Health Health
	// Summary é uma linha curta para a dica da bandeja.
	Summary string
}

// Module é uma função do app.
type Module interface {
	// Name identifica o módulo nas rotas e nos eventos ("homilies").
	Name() string
	// Title é o nome mostrado na tela ("Homilias").
	Title() string
	// Start inicia as tarefas em segundo plano até ctx acabar. Não bloqueia.
	Start(ctx context.Context)
	Status() Status
	MenuItems() []tray.Item
}

// Combine junta os estados dos módulos num só, para o ícone.
//
// Erro vence tudo. Trabalhando vence atenção: durante a sincronização o
// ícone mostra que algo está acontecendo, e a atenção volta quando termina.
func Combine(statuses ...Status) Status {
	combined := Status{Health: HealthIdle}
	var summaries []string
	for _, status := range statuses {
		if status.Health > combined.Health {
			combined.Health = status.Health
		}
		if status.Summary != "" {
			summaries = append(summaries, status.Summary)
		}
	}
	combined.Summary = strings.Join(summaries, " · ")
	return combined
}

// TrayState traduz o estado para o ícone.
func (h Health) TrayState() tray.State {
	switch h {
	case HealthBusy:
		return tray.StateBusy
	case HealthWarning:
		return tray.StateWarning
	case HealthError:
		return tray.StateError
	default:
		return tray.StateIdle
	}
}
