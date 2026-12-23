package ui

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed templates
var templateFiles embed.FS

// renderer guarda os templates: uma base (layout + trechos) e uma cópia da
// base para cada página, porque todas as páginas definem os mesmos blocos
// ("title" e "content").
type renderer struct {
	base  *template.Template
	pages map[string]*template.Template
}

func newRenderer() (*renderer, error) {
	base, err := template.New("").Funcs(templateFuncs).ParseFS(templateFiles,
		"templates/layout.html", "templates/partials/*.html")
	if err != nil {
		return nil, err
	}
	pageFiles, err := fs.Glob(templateFiles, "templates/pages/*.html")
	if err != nil {
		return nil, err
	}
	pages := map[string]*template.Template{}
	for _, file := range pageFiles {
		page, err := template.Must(base.Clone()).ParseFS(templateFiles, file)
		if err != nil {
			return nil, err
		}
		pages[strings.TrimSuffix(path.Base(file), ".html")] = page
	}
	return &renderer{base: base, pages: pages}, nil
}

// Page são os dados comuns a todas as páginas.
type Page struct {
	Title   string
	Active  string
	Version string
	Problem string
	// SetupPending esconde a navegação durante o assistente.
	SetupPending bool
	Data         any
}

func (r *renderer) page(w http.ResponseWriter, name string, page Page) {
	template, ok := r.pages[name]
	if !ok {
		http.Error(w, "página inexistente: "+name, http.StatusInternalServerError)
		return
	}
	r.write(w, template, "layout", page)
}

func (r *renderer) partial(w http.ResponseWriter, name string, data any) {
	r.write(w, r.base, name, data)
}

// write renderiza num buffer antes de responder: um erro no meio do
// template vira uma página de erro, e não uma página cortada.
func (r *renderer) write(w http.ResponseWriter, t *template.Template, name string, data any) {
	var buffer bytes.Buffer
	if err := t.ExecuteTemplate(&buffer, name, data); err != nil {
		http.Error(w, "erro ao montar a página: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buffer.Bytes())
}

var templateFuncs = template.FuncMap{
	"datetime":    formatDateTime,
	"date":        formatDate,
	"uploadDate":  formatUploadDate,
	"bytes":       formatBytes,
	"speed":       formatSpeed,
	"eta":         formatETA,
	"percent":     formatPercent,
	"percentNum":  percentNumber,
	"stageLabel":  stageLabel,
	"jobLabel":    jobStateLabel,
	"itemLabel":   itemStatusLabel,
	"day":         formatLiturgicalDay,
	"season":      seasonClass,
	"subject":     homilySubject,
	"count":       formatCount,
	"presetLabel": presetLabel,
	"presets":     func() []presetOption { return builtInPresets },
	"join":        strings.Join,
	"lower":       strings.ToLower,
	"add":         func(a, b int) int { return a + b },
	"dict":        dict,
}

var months = []string{"jan", "fev", "mar", "abr", "mai", "jun", "jul", "ago", "set", "out", "nov", "dez"}

func formatDateTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	now := time.Now()
	local := t.Local()
	clock := local.Format("15:04")
	switch {
	case sameDay(local, now):
		return "hoje às " + clock
	case sameDay(local, now.AddDate(0, 0, -1)):
		return "ontem às " + clock
	case sameDay(local, now.AddDate(0, 0, 1)):
		return "amanhã às " + clock
	}
	return fmt.Sprintf("%d de %s às %s", local.Day(), months[local.Month()-1], clock)
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// formatDate aceita o horário ISO que o serviço de homilias grava.
func formatDate(iso string) string {
	if iso == "" {
		return "—"
	}
	for _, layout := range []string{"2006-01-02T15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, iso, time.Local); err == nil {
			return formatDateTime(t)
		}
	}
	return iso
}

// formatUploadDate transforma AAAAMMDD em DD/MM/AAAA.
func formatUploadDate(value string) string {
	if len(value) != 8 {
		return ""
	}
	return value[6:8] + "/" + value[4:6] + "/" + value[0:4]
}

// seasons são os tempos litúrgicos, pela sigla dos títulos: o nome por extenso
// e a classe do CSS com a cor dele.
var seasons = []struct{ code, name, class string }{
	{"(STC)", "do Tempo Comum", "season-ordinary"},
	{"(SP)", "da Páscoa", "season-easter"},
	{"(SA)", "do Advento", "season-advent"},
	{"(SQ)", "da Quaresma", "season-lent"},
}

// formatLiturgicalDay troca a sigla do tempo litúrgico pelo nome.
func formatLiturgicalDay(day string) string {
	for _, season := range seasons {
		day = strings.Replace(day, season.code, season.name, 1)
	}
	return day
}

func seasonClass(day string) string {
	for _, season := range seasons {
		if strings.Contains(day, season.code) {
			return season.class
		}
	}
	return ""
}

// homilySubject tira do título o "Homilia 5af 17 STC - ", que a tela já mostra
// por extenso como dia litúrgico.
func homilySubject(title, day string) string {
	if prefix, subject, found := strings.Cut(title, " - "); found && day != "" && strings.HasPrefix(prefix, "Homilia ") {
		return subject
	}
	return title
}

// formatCount escreve a quantidade com o substantivo no número certo.
func formatCount(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func formatBytes(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024*1024:
		return fmt.Sprintf("%d KB", n/1024)
	case n < 1024*1024*1024:
		return decimalComma(fmt.Sprintf("%.1f MB", float64(n)/(1024*1024)))
	default:
		return decimalComma(fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024)))
	}
}

// decimalComma troca o ponto decimal pela vírgula do português.
func decimalComma(number string) string {
	return strings.Replace(number, ".", ",", 1)
}

func formatSpeed(bytesPerSecond int64) string {
	if bytesPerSecond <= 0 {
		return ""
	}
	return formatBytes(bytesPerSecond) + "/s"
}

func formatETA(seconds int) string {
	switch {
	case seconds <= 0:
		return ""
	case seconds < 60:
		return fmt.Sprintf("%d s", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
	default:
		return fmt.Sprintf("%d h %d min", seconds/3600, seconds%3600/60)
	}
}

func formatPercent(value *float64) string {
	if value == nil {
		return ""
	}
	return fmt.Sprintf("%.0f%%", *value)
}

func percentNumber(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

var stageLabels = map[string]string{
	"downloading":         "baixando",
	"merging":             "juntando vídeo e áudio",
	"extracting_audio":    "extraindo o áudio",
	"embedding_metadata":  "gravando informações",
	"embedding_thumbnail": "embutindo a capa",
	"embedding_subtitles": "embutindo legendas",
	"sponsorblock":        "removendo trechos",
	"remuxing":            "trocando o contêiner",
	"converting":          "convertendo",
	"moving":              "movendo para a pasta",
	"done":                "pronto",
	"skipped":             "já baixado antes",
}

// labelOr devolve o rótulo da chave, ou a própria chave se não houver um.
func labelOr(labels map[string]string, key string) string {
	if label, ok := labels[key]; ok {
		return label
	}
	return key
}

func stageLabel(stage string) string { return labelOr(stageLabels, stage) }

var jobLabels = map[string]string{
	"queued":      "na fila",
	"running":     "baixando",
	"done":        "concluído",
	"failed":      "com falha",
	"cancelled":   "cancelado",
	"interrupted": "interrompido",
}

func jobStateLabel(state any) string { return labelOr(jobLabels, fmt.Sprint(state)) }

var itemLabels = map[string]string{
	"downloaded":     "na pasta",
	"pending":        "pendente",
	"unavailable":    "fora do ar",
	"ignored":        "ignorado",
	"not_downloaded": "na playlist, não baixado",
}

func itemStatusLabel(status string) string { return labelOr(itemLabels, status) }

type presetOption struct{ Key, Label string }

// builtInPresets são as predefinições do serviço, com os rótulos da tela.
var builtInPresets = []presetOption{
	{"best_video", "Vídeo na melhor qualidade"},
	{"video_1080", "Vídeo até 1080p"},
	{"video_720", "Vídeo até 720p"},
	{"video_480", "Vídeo até 480p"},
	{"audio_mp3", "Só áudio (MP3)"},
	{"audio_m4a", "Só áudio (M4A)"},
	{"audio_opus", "Só áudio (Opus)"},
}

func presetLabel(key string) string {
	for _, preset := range builtInPresets {
		if preset.Key == key {
			return preset.Label
		}
	}
	return key
}

// dict monta um mapa nos templates, para passar vários valores a um trecho.
func dict(pairs ...any) map[string]any {
	result := map[string]any{}
	for i := 0; i+1 < len(pairs); i += 2 {
		result[fmt.Sprint(pairs[i])] = pairs[i+1]
	}
	return result
}
