package ui

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/install"
	"github.com/iagonca/Acervo/internal/modules/downloader"
	homiliesmodule "github.com/iagonca/Acervo/internal/modules/homilies"
	"github.com/iagonca/Acervo/internal/upgrade"
)

// SetupStep é uma etapa da instalação de componentes no assistente.
type SetupStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// State é pending, running, done, skipped ou failed.
	State string `json:"state"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Error string `json:"error"`
}

// Percent é o progresso do download da etapa, quando o tamanho é conhecido.
func (s SetupStep) Percent() float64 {
	if s.Total <= 0 {
		return 0
	}
	return float64(s.Done) * 100 / float64(s.Total)
}

// SetupSnapshot é a situação da instalação de componentes.
type SetupSnapshot struct {
	Running  bool        `json:"running"`
	Finished bool        `json:"finished"`
	Steps    []SetupStep `json:"steps"`
}

// Ready diz se dá para seguir: tudo instalado agora ou de antes.
func (s SetupSnapshot) Ready() bool {
	if s.Running || len(s.Steps) == 0 {
		return false
	}
	for _, step := range s.Steps {
		if step.State != "done" && step.State != "skipped" {
			return false
		}
	}
	return true
}

// Failed diz se alguma etapa falhou.
func (s SetupSnapshot) Failed() bool {
	for _, step := range s.Steps {
		if step.State == "failed" {
			return true
		}
	}
	return false
}

// MigrationResult diz o que a migração da instalação antiga trouxe.
type MigrationResult struct {
	ConfigImported bool
	TaskRemoved    bool
}

// SetupController é o que o assistente precisa do app.
type SetupController interface {
	Snapshot() SetupSnapshot
	StartInstall() error
	FindLegacy(ctx context.Context) (install.Legacy, error)
	Migrate(ctx context.Context, legacy install.Legacy, removeTask bool) (MigrationResult, error)
}

// Deps é tudo o que a interface usa do resto do app.
type Deps struct {
	Server     *Server
	Homilies   *homiliesmodule.Module
	Downloader *downloader.Module
	Upgrade    *upgrade.Manager
	Config     *config.Store
	Setup      SetupController
	Version    string
	Log        func(string)
	// Problem é um aviso que aparece em todas as páginas, ou vazio.
	Problem string

	PickFolder func(title, initial string) (string, error)
	OpenPath   func(path string) error
	Reveal     func(path string) error
	Restart    func() error
	Uninstall  func() error
}

// App liga as páginas e ações ao servidor.
type App struct {
	Deps
	render  *renderer
	library libraryCache
}

// Register cria as rotas no servidor.
func Register(deps Deps) (*App, error) {
	render, err := newRenderer()
	if err != nil {
		return nil, err
	}
	if deps.Log == nil {
		deps.Log = func(string) {}
	}
	a := &App{Deps: deps, render: render}
	a.routes()
	return a, nil
}

func (a *App) routes() {
	s := a.Server
	s.Handle("GET /{$}", a.setupGate(a.home))
	s.Handle("GET /partials/home", a.homeCards)
	s.Handle("POST /dialog/folder", a.pickFolder)
	s.Handle("POST /open", a.openPath)
	a.homiliesRoutes()
	a.downloaderRoutes()
	a.settingsRoutes()
	a.setupRoutes()
}

// page monta os dados comuns e renderiza uma página.
func (a *App) page(w http.ResponseWriter, name, title, active string, data any) {
	a.render.page(w, name, Page{
		Title:        title,
		Active:       active,
		Version:      a.Version,
		Problem:      a.Problem,
		SetupPending: !a.Config.Get().SetupCompleted,
		Data:         data,
	})
}

// setupGate leva ao assistente enquanto a primeira configuração não terminou.
func (a *App) setupGate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.Config.Get().SetupCompleted {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

// fail mostra um erro. Numa ação do htmx, o erro vai para a faixa de avisos
// da página; fora dele, vira uma página simples.
func (a *App) fail(w http.ResponseWriter, r *http.Request, err error) {
	message := friendlyError(err)
	a.Log("interface: " + message)
	if isHTMX(r) {
		retargetFlash(w)
		a.flash(w, "error", message)
		return
	}
	w.WriteHeader(http.StatusBadRequest)
	a.page(w, "error", "Algo deu errado", "", message)
}

// notice mostra uma mensagem de sucesso na faixa de avisos.
func (a *App) notice(w http.ResponseWriter, message string) {
	retargetFlash(w)
	a.flash(w, "ok", message)
}

// retargetFlash manda o htmx trocar a faixa de avisos em vez do alvo da ação.
func retargetFlash(w http.ResponseWriter) {
	w.Header().Set("HX-Retarget", "#flash")
	w.Header().Set("HX-Reswap", "innerHTML")
}

// flash desenha a faixa de avisos; kind é "ok" ou "error".
func (a *App) flash(w http.ResponseWriter, kind, message string) {
	a.render.partial(w, "flash", map[string]string{"Kind": kind, "Message": message})
}

func friendlyError(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "Demorou demais para responder. Confira a internet e tente de novo."
	}
	return err.Error()
}

// redirect navega para outra página, pelo htmx ou por redirecionamento.
// O destino às vezes vem do formulário (campo next), por isso só caminhos
// locais passam: "//outro.site" ou "https://..." levariam para fora do app.
func redirect(w http.ResponseWriter, r *http.Request, target string) {
	if !isLocalPath(target) {
		target = "/"
	}
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", target)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func isLocalPath(target string) bool {
	return strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "//") &&
		// O navegador ignora tab e quebra de linha: "/<tab>/site" vira "//site".
		!strings.Contains(target, "\\") && !strings.ContainsFunc(target, unicode.IsControl)
}

func formValue(r *http.Request, name string) string {
	return strings.TrimSpace(r.FormValue(name))
}
