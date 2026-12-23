package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/iagonca/Acervo/internal/modules/downloader"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// historyShown é quantos pedidos terminados a tela mostra.
const historyShown = 50

func (a *App) downloaderRoutes() {
	s := a.Server
	s.Handle("GET /downloads", a.setupGate(a.downloadsPage))
	s.Handle("GET /partials/downloads/queue", a.queuePartial)
	s.Handle("POST /downloads", a.enqueue)
	s.Handle("POST /downloads/inspect", a.inspect)
	s.Handle("POST /downloads/clear", a.clearHistory)
	s.Handle("POST /downloads/presets", a.savePreset)
	s.Handle("POST /downloads/presets/delete", a.deletePreset)
	s.Handle("POST /downloads/{id}/{action}", a.jobAction)
}

type downloadsData struct {
	Destination string
	Presets     []presetView
	Queue       queueData
}

// presetView leva a predefinição salva como JSON para o app.js preencher
// o formulário ao escolhê-la.
type presetView struct {
	Name string
	JSON string
}

type queueData struct {
	Active   []downloader.Job
	Finished []downloader.Job
	Hidden   int
}

func (a *App) queueData() queueData {
	var data queueData
	for _, job := range a.Downloader.Jobs() {
		switch {
		case !job.State.Finished():
			data.Active = append(data.Active, job)
		case len(data.Finished) < historyShown:
			data.Finished = append(data.Finished, job)
		default:
			data.Hidden++
		}
	}
	return data
}

func (a *App) downloadsPage(w http.ResponseWriter, r *http.Request) {
	data := downloadsData{Destination: a.Downloader.DefaultDestination(), Queue: a.queueData()}
	for _, preset := range a.Downloader.Presets() {
		encoded, _ := json.Marshal(preset)
		data.Presets = append(data.Presets, presetView{Name: preset.Name, JSON: string(encoded)})
	}
	a.page(w, "downloads", "Baixar", "downloads", data)
}

func (a *App) queuePartial(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "queue", a.queueData())
}

// requestFromForm monta o pedido a partir do formulário, com as opções nos
// nomes de ytdlp.Options. Campos vazios não entram, e valem os da
// predefinição.
func requestFromForm(r *http.Request) downloader.Request {
	options := map[string]any{}
	setText := func(key, field string) {
		if value := formValue(r, field); value != "" {
			options[key] = value
		}
	}
	checked := func(field string) bool { return r.FormValue(field) == "on" }

	setText("container", "opt.container")
	setText("codec", "opt.codec")
	setText("thumbnail", "opt.thumbnail")
	setText("sponsorblock", "opt.sponsorblock")
	setText("filename", "opt.filename")
	setText("custom_template", "opt.custom_template")
	setText("rate_limit", "opt.rate_limit")
	setText("cookies_browser", "opt.cookies_browser")
	if height, err := strconv.Atoi(formValue(r, "opt.max_height")); err == nil && height > 0 {
		options["max_height"] = height
	}
	options["embed_metadata"] = checked("opt.embed_metadata")
	options["embed_chapters"] = checked("opt.embed_chapters")
	options["skip_downloaded"] = checked("opt.skip_downloaded")

	if checked("opt.subtitles.download") || checked("opt.subtitles.embed") {
		languages := strings.FieldsFunc(formValue(r, "opt.subtitles.languages"), func(c rune) bool {
			return c == ',' || c == ' '
		})
		if len(languages) == 0 {
			languages = []string{"pt"}
		}
		options["subtitles"] = map[string]any{
			"download":  checked("opt.subtitles.download"),
			"embed":     checked("opt.subtitles.embed"),
			"auto":      checked("opt.subtitles.auto"),
			"languages": languages,
		}
	}
	options["playlist"] = map[string]any{
		"whole":   r.FormValue("opt.playlist.whole") != "no",
		"items":   formValue(r, "opt.playlist.items"),
		"reverse": checked("opt.playlist.reverse"),
	}

	return downloader.Request{
		URLs:        downloader.SplitURLs(r.FormValue("urls")),
		Destination: formValue(r, "destination"),
		Preset:      formValue(r, "preset"),
		Options:     options,
		ExtraArgs:   formValue(r, "extra_args"),
	}
}

func (a *App) enqueue(w http.ResponseWriter, r *http.Request) {
	job, err := a.Downloader.Enqueue(requestFromForm(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("HX-Trigger", "download-queued")
	a.notice(w, fmt.Sprintf("%s na fila, salvando em %s.", formatCount(len(job.Request.URLs), "link", "links"), job.Request.Destination))
}

// inspectView é o que a tela mostra de um link consultado.
type inspectView struct{ ytdlp.Inspection }

func (v inspectView) DurationText() string {
	if v.Duration <= 0 {
		return ""
	}
	return formatETA(int(v.Duration))
}

func (a *App) inspect(w http.ResponseWriter, r *http.Request) {
	urls := downloader.SplitURLs(r.FormValue("urls"))
	if len(urls) == 0 {
		a.fail(w, r, errors.New("cole um link para analisar"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), youtubeTimeout)
	defer cancel()
	inspection, err := a.Downloader.Inspect(ctx, urls[0])
	if err != nil {
		a.fail(w, r, err)
		return
	}
	view := inspectView{inspection}
	if !strings.HasPrefix(view.Thumbnail, "https://i.ytimg.com/") {
		view.Thumbnail = "" // a CSP só libera miniaturas do YouTube
	}
	a.render.partial(w, "inspect", map[string]any{"View": view, "More": len(urls) - 1})
}

func (a *App) jobAction(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var err error
	var message string
	switch r.PathValue("action") {
	case "cancel":
		err, message = a.Downloader.Cancel(id), "Pedido cancelado."
	case "retry":
		_, err = a.Downloader.Retry(id)
		message = "O pedido voltou para a fila."
	case "remove":
		err, message = a.Downloader.Remove(id), "Pedido removido do histórico."
	default:
		err = errors.New("ação desconhecida")
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.notice(w, message)
}

func (a *App) clearHistory(w http.ResponseWriter, r *http.Request) {
	a.Downloader.ClearFinished()
	a.notice(w, "Histórico limpo.")
}

func (a *App) savePreset(w http.ResponseWriter, r *http.Request) {
	request := requestFromForm(r)
	err := a.Downloader.SavePreset(downloader.UserPreset{
		Name:      formValue(r, "new_preset_name"),
		Preset:    request.Preset,
		Options:   request.Options,
		ExtraArgs: request.ExtraArgs,
	})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	// A lista de predefinições do formulário muda: recarrega a página.
	redirect(w, r, "/downloads?saved="+strconv.FormatInt(time.Now().Unix(), 10))
}

func (a *App) deletePreset(w http.ResponseWriter, r *http.Request) {
	if err := a.Downloader.DeletePreset(formValue(r, "preset_name")); err != nil {
		a.fail(w, r, err)
		return
	}
	redirect(w, r, "/downloads")
}
