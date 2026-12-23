package ui

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iagonca/Acervo/internal/dialog"
	"github.com/iagonca/Acervo/internal/modules/downloader"
	homiliesmodule "github.com/iagonca/Acervo/internal/modules/homilies"
	"github.com/iagonca/Acervo/internal/upgrade"
)

// staleAfter é quanto tempo sem sincronizar ainda conta como "em dia", com a
// sincronização diária ligada.
const staleAfter = 48 * time.Hour

// headline é a frase que abre a tela inicial: está tudo em dia ou não.
type headline struct {
	// Tone é ok, busy, warning ou error.
	Tone, Text, Detail string
	Link, LinkLabel    string
}

// homiliesHeadline mostra o problema mais importante, se houver algum.
func homiliesHeadline(h homiliesmodule.Snapshot, scheduled bool, now time.Time) headline {
	status := h.Status
	switch {
	case h.Running:
		return headline{Tone: "busy", Text: "Sincronizando as homilias…"}
	case status == nil && h.StatusError == "":
		return headline{Tone: "busy", Text: "Lendo a pasta das homilias…"}
	case status == nil:
		return headline{Tone: "error", Text: "Não foi possível ler as homilias", Detail: h.StatusError,
			Link: "/homilies/source", LinkLabel: "Conferir a pasta"}
	case status.NeedsAnchor:
		return headline{Tone: "warning", Text: "Falta indicar o ponto de partida",
			Detail: "A pasta já tem homilias, e o app precisa saber quais vídeos são elas.",
			Link:   "/homilies/anchor", LinkLabel: "Indicar agora"}
	case h.LastRun != nil && h.LastRun.Failed:
		return headline{Tone: "error", Text: "A última sincronização falhou", Detail: h.LastRun.Error,
			Link: "/homilies/log", LinkLabel: "Ver o registro"}
	case status.Pending > 0:
		return headline{Tone: "warning",
			Text:   formatCount(status.Pending, "homilia não pôde ser baixada", "homilias não puderam ser baixadas"),
			Detail: "O app tenta de novo a cada sincronização.",
			Link:   "/homilies?status=pending", LinkLabel: "Ver"}
	}
	last, err := time.ParseInLocation("2006-01-02T15:04:05", status.LastRun, time.Local)
	switch {
	case err != nil:
		return headline{Tone: "warning", Text: "Nenhuma sincronização ainda"}
	case scheduled && now.Sub(last) > staleAfter:
		return headline{Tone: "warning", Text: "As homilias não sincronizam há alguns dias",
			Detail: "Última vez: " + formatDateTime(last) + "."}
	}
	return headline{Tone: "ok", Text: "As homilias estão em dia", Detail: "Última verificação: " + formatDateTime(last) + "."}
}

// homeData é o que a tela inicial mostra.
type homeData struct {
	Headline  headline
	Homilies  homiliesmodule.Snapshot
	Running   []downloader.Job
	Queued    int
	Recent    []downloader.Job
	Updates   upgrade.Snapshot
	Scheduled bool
	Time      string
}

func (a *App) homeSnapshot() homeData {
	data := homeData{
		Homilies: a.Homilies.Snapshot(),
		Updates:  a.Upgrade.Snapshot(),
	}
	cfg := a.Config.Get()
	data.Scheduled, data.Time = cfg.Schedule.Enabled, cfg.Schedule.Time
	data.Headline = homiliesHeadline(data.Homilies, data.Scheduled, time.Now())
	for _, job := range a.Downloader.Jobs() {
		switch {
		case job.State == downloader.JobRunning:
			data.Running = append(data.Running, job)
		case job.State == downloader.JobQueued:
			data.Queued++
		case len(data.Recent) < 3:
			data.Recent = append(data.Recent, job)
		}
	}
	return data
}

func (a *App) home(w http.ResponseWriter, r *http.Request) {
	a.page(w, "home", "Início", "home", a.homeSnapshot())
}

// homeCards é o trecho que o SSE manda rebuscar quando algo muda.
func (a *App) homeCards(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "home-cards", a.homeSnapshot())
}

// pickFolder abre o seletor nativo e devolve o caminho em JSON para o
// app.js preencher o campo.
func (a *App) pickFolder(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	path, err := a.PickFolder("Escolha a pasta", formValue(r, "initial"))
	response := map[string]string{}
	switch {
	case errors.Is(err, dialog.ErrCancelled):
	case errors.Is(err, dialog.ErrUnsupported):
		response["error"] = "Digite o caminho da pasta no campo."
	case err != nil:
		response["error"] = err.Error()
	default:
		response["path"] = path
	}
	json.NewEncoder(w).Encode(response)
}

// openPath abre um arquivo ou pasta (ou mostra na pasta, com reveal=1).
// Só caminhos que o próprio app mostrou são aceitos: dentro da pasta das
// homilias ou de um destino da fila de downloads.
func (a *App) openPath(w http.ResponseWriter, r *http.Request) {
	path := filepath.Clean(formValue(r, "path"))
	if !a.allowedPath(path) {
		a.fail(w, r, errors.New("esse caminho não pertence às pastas do app"))
		return
	}
	open := a.OpenPath
	if r.FormValue("reveal") == "1" {
		open = a.Reveal
	} else if !opensSafely(path) {
		a.fail(w, r, errors.New("o app só abre vídeos, áudios e legendas. Use \"Na pasta\" para ver o arquivo"))
		return
	}
	if err := open(path); err != nil {
		if os.IsNotExist(err) {
			err = errors.New("o arquivo não está mais nesse lugar")
		}
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// opensSafely recusa programas e atalhos: a pasta das homilias é
// sincronizada, e um arquivo posto nela em outro computador chega aqui.
func opensSafely(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mkv", ".webm", ".mov", ".avi", ".flv", ".3gp",
		".mp3", ".m4a", ".opus", ".ogg", ".flac", ".wav", ".aac", ".mka",
		".srt", ".vtt", ".ass", ".lrc":
		return true
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (a *App) allowedPath(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	var roots []string
	if status := a.Homilies.Snapshot().Status; status != nil && status.DestinationDir != "" {
		roots = append(roots, status.DestinationDir)
	}
	for _, job := range a.Downloader.Jobs() {
		roots = append(roots, job.Request.Destination)
		for _, item := range job.Items {
			if item.File != "" && filepath.Clean(item.File) == path {
				return true
			}
		}
	}
	for _, root := range roots {
		root = filepath.Clean(root)
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
