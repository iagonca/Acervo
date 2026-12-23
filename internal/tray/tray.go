// Package tray é o ícone do app na área de notificação do Windows.
//
// O ícone muda de cor conforme o estado, a dica ao passar o mouse traz uma
// linha de resumo, e o menu é montado por quem usa o pacote: cada função do
// app (homilias, downloads) contribui com seus itens.
package tray

import (
	"sync"

	"fyne.io/systray"
)

// State é o que o ícone comunica.
type State int

const (
	StateIdle State = iota
	StateBusy
	StateWarning
	StateError
)

// Item é uma entrada do menu. Separator ignora os outros campos.
type Item struct {
	Title     string
	Tooltip   string
	OnClick   func()
	Separator bool
}

// Tray controla o ícone depois que ele está na tela.
type Tray struct {
	mu      sync.Mutex
	state   State
	tooltip string
}

// Run mostra o ícone e bloqueia até Quit. Precisa rodar na goroutine
// principal: a bandeja do Windows e a do macOS exigem a thread principal.
// onReady recebe o Tray já visível; onExit roda depois de Quit.
func Run(items []Item, onOpen func(), onReady func(*Tray), onExit func()) {
	t := &Tray{}
	systray.Run(func() {
		systray.SetTitle("")
		t.SetState(StateIdle, "Acervo")
		if onOpen != nil {
			// Clique simples no ícone abre a interface; o menu fica no
			// botão direito.
			systray.SetOnTapped(onOpen)
		}
		for _, item := range items {
			add(item)
		}
		if onReady != nil {
			onReady(t)
		}
	}, onExit)
}

func add(item Item) {
	if item.Separator {
		systray.AddSeparator()
		return
	}
	entry := systray.AddMenuItem(item.Title, item.Tooltip)
	go func() {
		for range entry.ClickedCh {
			if item.OnClick != nil {
				item.OnClick()
			}
		}
	}()
}

// SetState troca o ícone e a dica. Pode ser chamado de qualquer goroutine.
func (t *Tray) SetState(state State, tooltip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if state != t.state || t.tooltip == "" {
		systray.SetIcon(iconBytes(state))
	}
	if tooltip != t.tooltip {
		// A dica da bandeja do Windows corta em 127 caracteres.
		if len([]rune(tooltip)) > 120 {
			tooltip = string([]rune(tooltip)[:117]) + "..."
		}
		systray.SetTooltip(tooltip)
	}
	t.state, t.tooltip = state, tooltip
}

// Quit tira o ícone e faz Run retornar.
func Quit() { systray.Quit() }
