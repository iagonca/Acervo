package ui

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/install"
)

// setupSteps é a ordem do assistente. A ancoragem aparece sempre na lista,
// mas a página dela só pede algo quando é preciso.
var setupSteps = []struct{ Key, Label string }{
	{"migration", "Instalação antiga"},
	{"components", "Componentes"},
	{"destination", "Pasta"},
	{"playlist", "Playlist"},
	{"anchor", "Ponto de partida"},
	{"schedule", "Horário"},
}

func (a *App) setupRoutes() {
	s := a.Server
	s.Handle("GET /setup", a.setupStart)
	s.Handle("GET /setup/{step}", a.setupPage)
	s.Handle("POST /setup/migration", a.migrate)
	s.Handle("POST /setup/components", a.startInstall)
	s.Handle("GET /partials/setup/components", a.componentsPartial)
	s.Handle("POST /setup/finish", a.finishSetup)
}

type setupStepView struct {
	Key, Label string
	// State é done, current ou vazio.
	State string
}

type setupData struct {
	Step  string
	Steps []setupStepView
	// Next é o endereço da etapa seguinte.
	Next string

	Legacy      install.Legacy
	LegacyFound bool
	LegacyError string
	Components  SetupSnapshot
	Source      sourceData
	NeedsAnchor bool
	StatusError string
	Schedule    config.Schedule
}

func (a *App) setupStart(w http.ResponseWriter, r *http.Request) {
	if a.Config.Get().SetupCompleted {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/setup/"+setupSteps[0].Key, http.StatusSeeOther)
}

func (a *App) setupPage(w http.ResponseWriter, r *http.Request) {
	step := r.PathValue("step")
	index := -1
	for i, s := range setupSteps {
		if s.Key == step {
			index = i
		}
	}
	if index < 0 {
		http.NotFound(w, r)
		return
	}
	data := setupData{Step: step, Next: "/setup/finish"}
	if index+1 < len(setupSteps) {
		data.Next = "/setup/" + setupSteps[index+1].Key
	}
	for i, s := range setupSteps {
		view := setupStepView{Key: s.Key, Label: s.Label}
		switch {
		case i < index:
			view.State = "done"
		case i == index:
			view.State = "current"
		}
		data.Steps = append(data.Steps, view)
	}

	switch step {
	case "migration":
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		legacy, err := a.Setup.FindLegacy(ctx)
		switch {
		case err == nil:
			data.Legacy, data.LegacyFound = legacy, true
		case !errors.Is(err, install.ErrNoLegacyInstall):
			data.LegacyError = friendlyError(err)
		}
	case "components":
		data.Components = a.Setup.Snapshot()
	case "destination", "playlist":
		a.refreshStatusIfMissing()
		data.Source = a.sourceData()
		data.Source.Next = data.Next
	case "anchor":
		a.refreshStatusIfMissing()
		snapshot := a.Homilies.Snapshot()
		if snapshot.Status != nil {
			data.NeedsAnchor = snapshot.Status.NeedsAnchor
		} else {
			data.StatusError = snapshot.StatusError
		}
	case "schedule":
		data.Schedule = a.Config.Get().Schedule
	}
	a.page(w, "setup", "Configuração inicial", "", data)
}

// migrate procura de novo a instalação antiga em vez de confiar num caminho
// vindo do formulário.
func (a *App) migrate(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	legacy, err := a.Setup.FindLegacy(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	result, err := a.Setup.Migrate(ctx, legacy, r.FormValue("remove_task") == "on")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log("migração: config=" + yesNo(result.ConfigImported) +
		" tarefa removida=" + yesNo(result.TaskRemoved))
	// O config importado muda a situação das homilias.
	a.Homilies.RefreshStatus()
	redirect(w, r, "/setup/components")
}

// refreshStatusIfMissing só lê a pasta se ainda não houver situação lida. As
// ações do assistente já releem a situação depois de gravar, e a migração e a
// instalação também.
func (a *App) refreshStatusIfMissing() {
	if a.Homilies.Snapshot().Status == nil {
		a.Homilies.RefreshStatus()
	}
}

func yesNo(value bool) string {
	if value {
		return "sim"
	}
	return "não"
}

func (a *App) startInstall(w http.ResponseWriter, r *http.Request) {
	if err := a.Setup.StartInstall(); err != nil {
		a.fail(w, r, err)
		return
	}
	a.componentsPartial(w, r)
}

func (a *App) componentsPartial(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "setup-components", a.Setup.Snapshot())
}

// finishSetup grava o horário, a última escolha do assistente, e libera as
// outras telas.
func (a *App) finishSetup(w http.ResponseWriter, r *http.Request) {
	if _, err := a.saveScheduleForm(r, func(c *config.Config) { c.SetupCompleted = true }); err != nil {
		a.fail(w, r, err)
		return
	}
	go a.Homilies.RefreshStatus()
	redirect(w, r, "/")
}
