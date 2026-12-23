package homilies

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Os relatórios ficam na pasta do OneDrive, para quem só consome os vídeos.
// O texto é pré-visualizado na listagem do OneDrive, inclusive no celular; o
// painel traz o detalhe. Nenhum dos dois pode ter jargão nem link externo, nem
// mensagens de erro: a pasta pode ser compartilhada, e elas trazem caminhos com
// o nome da pessoa. O motivo aparece no app e no log.
const (
	statusFileName    = "Status das homilias.txt"
	dashboardFileName = "Painel de homilias.html"
)

//go:embed report.css
var reportStyle string

// DownloadedItem é uma homilia baixada na sincronização.
type DownloadedItem struct{ Number, Title, FileName string }

// Failure é um download que não deu certo e será tentado de novo.
type Failure struct {
	Title    string
	Attempts int
	Message  string
	// Exhausted diz que o limite de tentativas foi atingido.
	Exhausted bool
}

// UnavailableItem é um vídeo que saiu do ar.
type UnavailableItem struct{ Title, Reason string }

// Result é o que aconteceu numa sincronização.
type Result struct {
	Finished      time.Time
	PlaylistTotal int
	Downloaded    []DownloadedItem
	Failures      []Failure
	Unavailable   []UnavailableItem
	PendingTotal  int
	LibraryTotal  int
	Duration      time.Duration
	// Fatal é o motivo de a sincronização não ter chegado ao fim.
	Fatal string

	gaps   []gap
	notify bool
}

func (r *Result) readableTime() string { return r.Finished.Format("02/01/2006 às 15:04") }

// Notification é o aviso a mostrar no Windows. ok é false quando não há nada
// que mereça interromper a pessoa, ou quando ela desligou os avisos.
func (r *Result) Notification() (title, message string, ok bool) {
	switch {
	case !r.notify:
	case r.Fatal != "":
		return "Homilias — erro", r.Fatal, true
	case len(r.Failures) > 0:
		return "Homilias — falha", fmt.Sprintf("%d download(s) falharam. Serão retentados.", len(r.Failures)), true
	case len(r.Downloaded) > 0:
		return "Homilias", fmt.Sprintf("%d nova(s) homilia(s) baixada(s).", len(r.Downloaded)), true
	}
	return "", "", false
}

func writeReports(directory string, r *Result) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(directory, statusFileName), []byte(renderStatus(r)), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(directory, dashboardFileName), []byte(renderDashboard(r)), 0o644)
}

func renderStatus(r *Result) string {
	rule := strings.Repeat("-", 60)
	lines := []string{
		"HOMILIAS - SITUAÇÃO",
		strings.Repeat("=", 60),
		"",
		"Última verificação: " + r.readableTime(),
		fmt.Sprintf("Total de homilias na pasta: %d", r.LibraryTotal),
		"",
	}
	switch {
	case r.Fatal != "":
		lines = append(lines,
			"ATENÇÃO: a verificação de hoje não foi concluída.",
			"",
			"As homilias já baixadas continuam na pasta, intactas.",
			"Se isso se repetir por mais de dois dias, avise o responsável.",
			"")
	case len(r.Failures) > 0:
		lines = append(lines, "ATENÇÃO: algumas homilias não puderam ser baixadas.", "")
		for _, failure := range r.Failures {
			lines = append(lines, "  - "+failure.Title)
		}
		lines = append(lines,
			"",
			"O programa vai tentar de novo automaticamente nos próximos dias.",
			"Não é preciso fazer nada.",
			"")
	case len(r.Downloaded) > 0:
		lines = append(lines, fmt.Sprintf("%d homilia(s) nova(s) adicionada(s):", len(r.Downloaded)), "")
		for _, item := range r.Downloaded {
			lines = append(lines, "  "+item.Number+" - "+item.Title)
		}
		lines = append(lines, "")
	default:
		lines = append(lines, "Tudo em dia. Nenhuma homilia nova desde a última verificação.", "")
	}
	if len(r.gaps) > 0 {
		lines = append(lines,
			rule,
			"DIAS QUE NÃO ESTÃO NA PASTA",
			"",
			"Estas homilias não foram encontradas. Pode ser que não tenham",
			"sido publicadas, ou que tenham sido retiradas do canal.",
			"")
		for _, gap := range r.gaps {
			lines = append(lines, "  - "+gap.readable())
		}
		lines = append(lines, "")
	}
	lines = append(lines,
		rule,
		"Este arquivo é atualizado sozinho a cada verificação.",
		`Para mais detalhes, abra o "Painel de homilias.html" nesta pasta.`)
	return strings.Join(lines, "\n") + "\n"
}

var escapeHTML = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#x27;").Replace

func banner(kind, title, body string) string {
	return `<div class="card banner ` + kind + `"><h2>` + escapeHTML(title) + `</h2>` + body + `</div>`
}

func statusBanner(r *Result) string {
	switch {
	case r.Fatal != "":
		return banner("bad", "A verificação não foi concluída",
			`<p class="detail">As homilias já baixadas continuam na pasta, intactas.</p>`)
	case len(r.Failures) > 0:
		return banner("warning", fmt.Sprintf("%d download(s) não concluído(s)", len(r.Failures)),
			`<p class="detail">O programa tentará de novo automaticamente nas próximas verificações.</p>`)
	case len(r.Downloaded) > 0:
		return banner("good", fmt.Sprintf("%d homilia(s) nova(s)", len(r.Downloaded)),
			`<p class="detail">Baixadas e disponíveis na pasta.</p>`)
	}
	return banner("good", "Tudo em dia",
		`<p class="detail">Nenhuma homilia nova desde a última verificação.</p>`)
}

func stats(r *Result) string {
	var html strings.Builder
	html.WriteString(`<div class="card stats">`)
	for _, item := range []struct {
		value int
		label string
	}{
		{r.LibraryTotal, "homilias na pasta"},
		{r.PlaylistTotal, "vídeos no canal"},
		{len(r.gaps), "dias faltando"},
		{r.PendingTotal, "a retentar"},
	} {
		fmt.Fprintf(&html, `<div><span class="value">%d</span><span class="label">%s</span></div>`, item.value, item.label)
	}
	html.WriteString(`</div>`)
	return html.String()
}

// listCard recebe os itens já em HTML.
func listCard(title string, items []string) string {
	if len(items) == 0 {
		return ""
	}
	return `<div class="card"><h3>` + escapeHTML(title) + `</h3>` + bulletList(items) + `</div>`
}

func bulletList(items []string) string {
	return `<ul><li>` + strings.Join(items, `</li><li>`) + `</li></ul>`
}

func gapsCard(r *Result) string {
	if len(r.gaps) == 0 {
		return ""
	}
	var items []string
	for _, gap := range r.gaps {
		items = append(items, escapeHTML(gap.readable()))
	}
	return `<div class="card"><h3>Dias ausentes na sequência</h3>` +
		`<p class="detail">Estes dias litúrgicos não estão na pasta. Podem não ter sido publicados, ou ter saído do canal.</p>` +
		bulletList(items) + `</div>`
}

func renderDashboard(r *Result) string {
	var downloaded, failures, unavailable []string
	for _, item := range r.Downloaded {
		downloaded = append(downloaded, `<span class="number">`+escapeHTML(item.Number)+`</span>`+escapeHTML(item.Title))
	}
	for _, failure := range r.Failures {
		limit := ""
		if failure.Exhausted {
			limit = " — limite atingido"
		}
		failures = append(failures, fmt.Sprintf(`%s<br><span class="detail">tentativa %d%s</span>`,
			escapeHTML(failure.Title), failure.Attempts, limit))
	}
	for _, item := range r.Unavailable {
		unavailable = append(unavailable, escapeHTML(item.Title)+`<br><span class="detail">`+escapeHTML(item.Reason)+`</span>`)
	}
	body := statusBanner(r) + stats(r) +
		listCard("Adicionadas nesta verificação", downloaded) +
		listCard("Não concluídos", failures) +
		listCard("Retirados do canal", unavailable) +
		gapsCard(r)

	return `<!doctype html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Painel de homilias</title>
<style>` + "\n" + reportStyle + `</style>
</head>
<body>
<div class="wrapper">
<h1>Homilias</h1>
<p class="subtitle">Verificado em ` + r.readableTime() + "\n · " +
		strconv.FormatFloat(r.Duration.Seconds(), 'f', 1, 64) + `s</p>
` + body + `
<footer>Atualizado automaticamente a cada verificação.</footer>
</div>
</body>
</html>
`
}
