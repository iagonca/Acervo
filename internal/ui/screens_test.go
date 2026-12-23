package ui

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/modules/downloader"
	homiliesmodule "github.com/iagonca/Acervo/internal/modules/homilies"
	"github.com/iagonca/Acervo/internal/upgrade"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// TestExportScreens grava as telas como páginas soltas, com dados inventados,
// para as imagens do manual e do site. Só roda com ACERVO_SCREENS apontando
// para uma pasta; docs/desenvolvimento.md diz como usar.
func TestExportScreens(t *testing.T) {
	out := os.Getenv("ACERVO_SCREENS")
	if out == "" {
		t.Skip("ACERVO_SCREENS não definida")
	}
	const folder, videos = `C:\Users\Secretaria\OneDrive\Homilias`, `C:\Users\Secretaria\Downloads`
	ta := newTestApp(t, true)
	ta.seedDemo()
	scripts := regexp.MustCompile(`(?s)<script.*?</script>| hx-(get|trigger|ext)="[^"]*"| sse-connect="[^"]*"`)
	save := func(name string, w *httptest.ResponseRecorder) {
		body := scripts.ReplaceAllString(w.Body.String(), "")
		body = strings.NewReplacer(ta.folder, folder, "0.1.0-teste", "1.0.0", "/static/", "static/").Replace(body)
		// O app.js aplicaria a largura das barras.
		body = regexp.MustCompile(`data-width="([\d.]+)"`).ReplaceAllString(body, `style="width:$1%"`)
		if err := os.WriteFile(filepath.Join(out, name+".html"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	page := func(name, template, active string, data any) {
		w := httptest.NewRecorder()
		ta.app.page(w, template, "Acervo", active, data)
		save(name, w)
	}
	get := func(name, path string) { save(name, ta.do("GET", path, nil)) }

	os.MkdirAll(filepath.Join(out, "static"), 0o755)
	for _, name := range []string{"style.css", "icon.svg"} {
		data, _ := os.ReadFile("static/" + name)
		os.WriteFile(filepath.Join(out, "static", name), data, 0o644)
	}

	now := time.Now()
	percent := 62.0
	running := downloader.Job{ID: "1", State: downloader.JobRunning, CreatedAt: now, Request: downloader.Request{
		URLs: []string{"https://www.youtube.com/watch?v=exemplo"}, Destination: videos, Preset: "video_1080"},
		Items: []*downloader.Item{{ID: "a", Title: "Coral da paróquia: concerto de Natal", Stage: "downloading",
			Percent: &percent, Speed: 6_400_000, ETA: 48}}}
	done := downloader.Job{ID: "2", State: downloader.JobDone, CreatedAt: now.Add(-3 * time.Hour), FinishedAt: now.Add(-3 * time.Hour), OK: 1,
		Request: downloader.Request{URLs: []string{"https://www.youtube.com/watch?v=exemplo2"}, Destination: videos, Preset: "audio_mp3"},
		Items:   []*downloader.Item{{ID: "b", Title: "Curso de liturgia, aula 3", Stage: "done", Done: true, File: videos + `\aula3.mp3`}}}

	home := ta.app.homeSnapshot()
	home.Homilies.NextRun = time.Date(now.Year(), now.Month(), now.Day()+1, 7, 0, 0, 0, time.Local)
	home.Updates = upgrade.Snapshot{}
	home.Homilies.Status.Pending = 0
	home.Headline = homiliesHeadline(home.Homilies, true, now)
	home.Recent = []downloader.Job{done}
	page("inicio", "home", "home", home)
	syncing := home
	syncing.Homilies.Running = true
	syncing.Homilies.Log = []string{"Consultando a playlist…", "1 homilia nova", "Baixando 1587 - Homilia 5af 4 SA - O Benedictus de Zacarias"}
	syncing.Headline = homiliesHeadline(syncing.Homilies, true, now)
	page("inicio-sincronizando", "home", "home", syncing)
	failed := home
	failed.Homilies.LastRun = &homiliesmodule.Run{Failed: true, Error: "Sem conexão com o YouTube."}
	failed.Headline = homiliesHeadline(failed.Homilies, true, now)
	failed.Running, failed.Recent = []downloader.Job{running}, nil
	failed.Updates.PendingRestart = "1.1.0"
	page("inicio-falha", "home", "home", failed)

	get("biblioteca", "/homilies")
	get("playlist-e-pasta", "/homilies/source")
	page("registro", "homilies-log", "homilies", homiliesmodule.Snapshot{
		LastRun: &homiliesmodule.Run{Scheduled: true, Started: now.Add(-5 * time.Minute), Finished: now.Add(-3 * time.Minute)},
		Log:     []string{"Consultando a playlist…", "1586 vídeos na playlist, 1 novo", "Baixando 1586 - Homilia 4af 4 SA - João é o seu nome", "Pronto: 1 homilia baixada"}})
	ta.youtube.playlist = ytdlp.Playlist{Declared: 3, Entries: []ytdlp.Entry{{ID: "v1", Title: "Homilia 4af 4 SA - João é o seu nome"},
		{ID: "v2", Title: "Homilia 3af 4 SA - O canto de Maria"}, {ID: "v3", Title: "Homilia 2af 4 SA - Bendita és tu"}}}
	anchor := ta.do("GET", "/homilies/anchor", nil)
	options := ta.do("GET", "/partials/homilies/anchor-options", nil).Body.String()
	body := regexp.MustCompile(`(?s)<p class="status busy">.*?</p>`).ReplaceAllLiteralString(anchor.Body.String(), options)
	anchor.Body.Reset()
	anchor.Body.WriteString(body)
	save("ponto-de-partida", anchor)

	page("baixar", "downloads", "downloads", downloadsData{Destination: videos,
		Queue: queueData{Active: []downloader.Job{running}, Finished: []downloader.Job{done}}})
	settings := settingsData{Config: ta.config.Get(), ConcurrencyChoices: []int{1, 2, 3, 4, 5}, NextRun: home.Homilies.NextRun,
		Updates: upgrade.Snapshot{LastCheck: now.Add(-time.Hour), Components: []upgrade.Component{
			{Name: "Acervo", Installed: "1.0.0", Latest: "1.0.0"}, {Name: "yt-dlp", Installed: "2026.12.12", Latest: "2026.12.12"},
			{Name: "deno", Installed: "2.9.9", Latest: "2.9.9"}, {Name: "ffmpeg", Installed: "9.1", Latest: "9.1"}}}}
	settings.Config.Downloader.DefaultDestination = videos
	page("configuracoes", "settings", "settings", settings)

	ta.config.Update(func(c *config.Config) { c.SetupCompleted = false })
	ta.setup.snapshot = SetupSnapshot{Running: true, Steps: []SetupStep{{Label: "yt-dlp (baixa os vídeos)", State: "done"},
		{Label: "Deno (usado pelo yt-dlp para ler o YouTube)", State: "running", Done: 21 << 20, Total: 44 << 20},
		{Label: "ffmpeg (junta áudio e vídeo)", State: "pending"}}}
	for _, step := range []string{"migration", "components", "destination", "playlist", "schedule"} {
		get("assistente-"+step, "/setup/"+step)
	}
}

// seedDemo põe na pasta um fim de Advento inventado, com uma quinta faltando.
func (ta *testApp) seedDemo() {
	days := []string{
		"Homilia Sab 34 STC - Vigiai e orai", "Homilia Dom 1 SA - Ficai acordados",
		"Homilia 2af 1 SA - Senhor, eu não sou digno", "Homilia 3af 3 SA - Os dois filhos",
		"Homilia 4af 3 SA - Ide contar a João", "Homilia 6af 3 SA - Uma lâmpada que arde",
		"Homilia Sab 3 SA - A genealogia de Jesus", "Homilia Dom 4 SA - Faça-se em mim",
		"Homilia 2af 4 SA - Bendita és tu entre as mulheres", "Homilia 3af 4 SA - O canto de Maria",
		"Homilia 4af 4 SA - João é o seu nome",
	}
	downloaded := map[string]any{}
	for i, title := range days {
		number := fmt.Sprint(1586 - len(days) + 1 + i)
		name := number + " - " + title + ".mp4"
		ta.addFile(name)
		if err := os.Truncate(filepath.Join(ta.folder, name), int64(96+i*17%60)<<20); err != nil {
			ta.t.Fatal(err)
		}
		downloaded[number] = map[string]string{"number": number, "title": title, "file_name": name,
			"upload_date": time.Now().AddDate(0, 0, i-len(days)+1).Format("20060102")}
	}
	state, _ := json.Marshal(map[string]any{"downloaded": downloaded,
		"pending":      map[string]any{"p1": map[string]any{"title": "Homilia 5af 3 SA - O sonho de José", "attempts": 2, "last_error": "O YouTube recusou o download (403)."}},
		"last_listing": []map[string]string{{"id": "1586", "title": "x"}, {"id": "p1", "title": "Homilia 5af 3 SA - O sonho de José"}},
		"last_run":     time.Now().Add(-3 * time.Minute).Format("2006-01-02T15:04:05")})
	ta.setState(string(state))
}
