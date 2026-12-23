// Package app monta o Acervo: junta configuração, módulos, atualizador,
// interface e bandeja, e implementa o que o assistente da primeira execução
// precisa (instalar componentes e migrar a instalação antiga).
package app

import (
	"context"
	"errors"
	"runtime"
	"sync"

	"github.com/iagonca/Acervo/internal/components"
	"github.com/iagonca/Acervo/internal/events"
	"github.com/iagonca/Acervo/internal/install"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/ui"
)

// SetupTopic é o tópico dos eventos da instalação de componentes.
const SetupTopic = "setup"

// Components instala o que o app baixa. É o *upgrade.Manager, que também
// mantém tudo atualizado; os testes usam um dublê.
type Components interface {
	YtDlpVersion() string
	InstallYtDlp(ctx context.Context, progress components.ProgressFunc) error
	InstallTool(ctx context.Context, tool install.Tool, progress components.ProgressFunc) error
}

// Installer implementa ui.SetupController.
type Installer struct {
	Layout     paths.Layout
	Components Components
	// Finished roda ao fim da instalação, com ou sem erro (ex.: reler a
	// situação das homilias).
	Finished func()
	Bus      *events.Bus
	Log      func(string)
	// GOOS permite testar o comportamento de cada sistema.
	GOOS string

	// Legacy e Migration são trocáveis nos testes.
	FindLegacyFunc   func(ctx context.Context) (install.Legacy, error)
	RemoveLegacyTask func(ctx context.Context) error

	mu       sync.Mutex
	snapshot ui.SetupSnapshot
}

// installStep é uma etapa: skip diz se já está feita, run a executa.
type installStep struct {
	key, label string
	skip       func() bool
	run        func(ctx context.Context) error
}

func (i *Installer) goos() string {
	if i.GOOS != "" {
		return i.GOOS
	}
	return runtime.GOOS
}

func (i *Installer) steps() []installStep {
	// Fora do Windows (desenvolvimento) as ferramentas vêm do sistema: os
	// pacotes baixados são .exe.
	notWindows := i.goos() != "windows"
	progress := func(key string) components.ProgressFunc {
		return func(done, total int64) { i.progress(key, done, total) }
	}
	tool := func(tool install.Tool, label string) installStep {
		return installStep{tool.Name, label,
			func() bool { return notWindows || tool.Installed(i.Layout.ToolsDir()) },
			func(ctx context.Context) error { return i.Components.InstallTool(ctx, tool, progress(tool.Name)) },
		}
	}
	return []installStep{
		{"ytdlp", "yt-dlp (baixa os vídeos)",
			func() bool { return notWindows || i.Components.YtDlpVersion() != "" },
			func(ctx context.Context) error { return i.Components.InstallYtDlp(ctx, progress("ytdlp")) },
		},
		tool(install.Deno, "Deno (usado pelo yt-dlp para ler o YouTube)"),
		tool(install.FFmpeg, "ffmpeg (junta áudio e vídeo)"),
	}
}

func (i *Installer) log(message string) {
	if i.Log != nil {
		i.Log(message)
	}
}

func (i *Installer) update(change func(*ui.SetupSnapshot)) {
	i.mu.Lock()
	change(&i.snapshot)
	i.mu.Unlock()
	i.publish()
}

func (i *Installer) publish() {
	if i.Bus != nil {
		i.Bus.Publish(SetupTopic, nil)
	}
}

// stepViews monta as etapas para a tela, com o estado inicial de cada uma.
func stepViews(steps []installStep, state func(installStep) string) []ui.SetupStep {
	views := make([]ui.SetupStep, 0, len(steps))
	for _, step := range steps {
		views = append(views, ui.SetupStep{Key: step.key, Label: step.label, State: state(step)})
	}
	return views
}

// Snapshot devolve a situação atual. Antes da primeira instalação, lista
// as etapas marcando as que já estão feitas.
func (i *Installer) Snapshot() ui.SetupSnapshot {
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.snapshot.Steps) == 0 {
		i.snapshot.Steps = stepViews(i.steps(), func(step installStep) string {
			if step.skip() {
				return "skipped"
			}
			return "pending"
		})
	}
	snapshot := i.snapshot
	snapshot.Steps = append([]ui.SetupStep(nil), i.snapshot.Steps...)
	return snapshot
}

// progress recebe o andamento dos downloads.
func (i *Installer) progress(step string, done, total int64) {
	i.update(func(s *ui.SetupSnapshot) {
		for index := range s.Steps {
			if s.Steps[index].Key == step {
				s.Steps[index].Done, s.Steps[index].Total = done, total
			}
		}
	})
}

// StartInstall roda as etapas em segundo plano, uma por vez. A primeira
// falha, que costuma ser falta de internet, interrompe as seguintes.
func (i *Installer) StartInstall() error {
	steps := i.steps()
	fresh := ui.SetupSnapshot{Running: true, Steps: stepViews(steps, func(installStep) string { return "pending" })}
	// Checar e marcar sob a mesma trava: dois cliques seguidos em
	// "Instalar" não podem iniciar duas instalações.
	i.mu.Lock()
	if i.snapshot.Running {
		i.mu.Unlock()
		return nil
	}
	i.snapshot = fresh
	i.mu.Unlock()
	i.publish()

	go func() {
		defer func() {
			i.update(func(s *ui.SetupSnapshot) { s.Running, s.Finished = false, true })
			if i.Finished != nil {
				i.Finished()
			}
		}()
		for index, step := range steps {
			setState := func(state, message string) {
				i.update(func(s *ui.SetupSnapshot) { s.Steps[index].State, s.Steps[index].Error = state, message })
			}
			if step.skip() {
				setState("skipped", "")
				continue
			}
			setState("running", "")
			if err := step.run(context.Background()); err != nil {
				i.log("instalação de " + step.key + ": " + err.Error())
				setState("failed", err.Error())
				return
			}
			setState("done", "")
		}
	}()
	return nil
}

// FindLegacy procura a instalação antiga (tarefa agendada + .bat).
func (i *Installer) FindLegacy(ctx context.Context) (install.Legacy, error) {
	if i.FindLegacyFunc != nil {
		return i.FindLegacyFunc(ctx)
	}
	return install.FindLegacy(ctx)
}

// Migrate traz o config da instalação antiga e, se pedido, remove
// a tarefa agendada dela.
func (i *Installer) Migrate(ctx context.Context, legacy install.Legacy, removeTask bool) (ui.MigrationResult, error) {
	var result ui.MigrationResult
	var err error
	if result.ConfigImported, err = install.ImportConfig(legacy, i.Layout.HomiliesConfig()); err != nil {
		return result, err
	}
	if removeTask {
		remove := i.RemoveLegacyTask
		if remove == nil {
			remove = install.RemoveLegacyTask
		}
		if err := remove(ctx); err != nil {
			return result, errors.New("a configuração foi importada, mas a tarefa antiga não pôde ser removida: " + err.Error())
		}
		result.TaskRemoved = true
	}
	return result, nil
}
