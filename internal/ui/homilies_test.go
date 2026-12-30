package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/homilies"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// fakeYouTube responde à sincronização e às telas sem ir à rede.
type fakeYouTube struct {
	playlist ytdlp.Playlist
}

func (f *fakeYouTube) ListPlaylist(context.Context, string) (ytdlp.Playlist, error) {
	return f.playlist, nil
}

func (f *fakeYouTube) FetchVideo(context.Context, string) (ytdlp.Video, error) {
	return ytdlp.Video{}, &ytdlp.Error{Message: "sem rede no teste"}
}

func (f *fakeYouTube) DownloadFile(context.Context, ytdlp.FileRequest) (string, error) {
	return "", &ytdlp.Error{Message: "sem rede no teste"}
}

// addFile põe um vídeo na pasta das homilias.
func (ta *testApp) addFile(name string) {
	ta.t.Helper()
	if err := os.WriteFile(filepath.Join(ta.folder, name), []byte("video"), 0o644); err != nil {
		ta.t.Fatal(err)
	}
}

// setState troca o state.json e relê a situação.
func (ta *testApp) setState(state string) {
	ta.t.Helper()
	if err := os.WriteFile(ta.stateFile, []byte(state), 0o644); err != nil {
		ta.t.Fatal(err)
	}
	ta.app.Homilies.RefreshStatus()
}

// itemStatus devolve a situação de um vídeo na biblioteca.
func (ta *testApp) itemStatus(videoID string) string {
	ta.t.Helper()
	library, err := ta.app.Homilies.Library()
	if err != nil {
		ta.t.Fatal(err)
	}
	for _, item := range library.Items {
		if item.ID == videoID {
			return item.Status
		}
	}
	return ""
}

const testState = `{
	"downloaded": {
		"a": {"number": "1561", "title": "A", "file_name": "1561 - Homilia 2af 17 STC - X.mp4", "upload_date": "20240315"},
		"b": {"number": "1562", "title": "B", "file_name": "1562 - Homilia 5af 17 STC - Y.mp4"}
	},
	"pending": {"p1": {"title": "Homilia travada", "attempts": 2, "last_error": "HTTP 403"}},
	"last_listing": [{"id": "b", "title": "B"}, {"id": "p1", "title": "P"}, {"id": "n1", "title": "Charbel"}],
	"last_run": "2026-09-29T07:00:05"
}`

func (ta *testApp) seedLibrary() {
	ta.addFile("1561 - Homilia 2af 17 STC - X.mp4")
	ta.addFile("1562 - Homilia 5af 17 STC - Y.mp4")
	ta.setState(testState)
}

func TestLibraryOrdersAttentionFirstThenNewestFiles(t *testing.T) {
	ta := newTestApp(t, true)
	ta.seedLibrary()
	if err := os.Truncate(filepath.Join(ta.folder, "1561 - Homilia 2af 17 STC - X.mp4"), 19_000_000); err != nil {
		t.Fatal(err)
	}
	w := ta.do("GET", "/homilies", nil)
	expectContains(t, w, "Biblioteca", "Homilia travada", "HTTP 403", "Baixar agora", "Número fixo",
		"terça-feira da 17ª semana", "18,1 MB", "na playlist, não baixado")

	body := w.Body.String()
	last := -1
	for _, fragment := range []string{"Homilia travada", "Charbel", `<td class="num">1562`, `<td class="num">1561`} {
		index := strings.Index(body, fragment)
		if index < last {
			t.Fatalf("ordem errada: %q apareceu antes do esperado", fragment)
		}
		last = index
	}
}

func TestItemActionsChangeTheStateAndReloadTheTable(t *testing.T) {
	ta := newTestApp(t, true)
	ta.seedLibrary()
	w := ta.do("POST", "/homilies/items/p1/number", url.Values{"number": {"1558a"}})
	expectContains(t, w, "Número fixo salvo: 1558a")
	if w.Header().Get("HX-Trigger") != "library-changed" {
		t.Fatal("a ação não pediu para recarregar a tabela")
	}
	for _, step := range []struct{ action, want string }{
		{"ignore", homilies.ItemIgnored}, {"unignore", homilies.ItemNotDownloaded},
	} {
		ta.do("POST", "/homilies/items/p1/"+step.action, nil)
		if got := ta.itemStatus("p1"); got != step.want {
			t.Fatalf("depois de %s, a situação é %q", step.action, got)
		}
	}
}

func TestActionErrorGoesToTheFlash(t *testing.T) {
	ta := newTestApp(t, true)
	w := ta.do("POST", "/homilies/items/p1/number", url.Values{"number": {"15-58"}})
	expectContains(t, w, "Número inválido")
	if w.Header().Get("HX-Retarget") != "#flash" {
		t.Fatal("o erro deveria ir para a faixa de avisos")
	}
}

func TestSourcePageAndPlaylistFlow(t *testing.T) {
	ta := newTestApp(t, true)
	ta.seedLibrary()
	expectContains(t, ta.do("GET", "/homilies/source", nil), "Link da playlist", "Pasta das homilias", ta.folder, "Escolher")

	ta.youtube.playlist = ytdlp.Playlist{Title: "Homilia diária", Channel: "Canal", Declared: 1688,
		Entries: []ytdlp.Entry{{ID: "x", Title: "Última"}}}
	expectContains(t, ta.do("POST", "/homilies/playlist/check", url.Values{"playlist_url": {"PLnova12345"}}),
		"Homilia diária", "1688 vídeos", "Última")

	w := ta.do("POST", "/homilies/playlist", url.Values{"playlist_url": {"PLnova12345"}})
	if w.Header().Get("HX-Redirect") != "/homilies/anchor?changed=1&next=" {
		t.Fatalf("trocar a playlist com acervo deveria levar à ancoragem: %q", w.Header().Get("HX-Redirect"))
	}
}

func TestAnchorFlow(t *testing.T) {
	ta := newTestApp(t, true)
	ta.addFile("1562 - Y.mp4")
	expectContains(t, ta.do("GET", "/homilies/anchor", nil), "Ponto de partida", "Consultando a playlist")
	ta.youtube.playlist = ytdlp.Playlist{Declared: 2, Entries: []ytdlp.Entry{{ID: "v1", Title: "Homily Tue"}, {ID: "v2", Title: "Homily Mon"}}}
	expectContains(t, ta.do("GET", "/partials/homilies/anchor-options", nil), "1562 - Y.mp4", "Homily Tue", `value="v2"`)

	w := ta.do("POST", "/homilies/anchor", url.Values{"video": {"v1"}, "before": {"0"}, "file": {"1562 - Y.mp4"}})
	if w.Header().Get("HX-Redirect") != "/homilies" {
		t.Fatalf("ancoragem: %q", w.Header().Get("HX-Redirect"))
	}
	if status := ta.app.Homilies.Snapshot().Status; status.KnownIDs != 2 || status.NeedsAnchor {
		t.Fatalf("situação = %+v", status)
	}
}

func TestLogPage(t *testing.T) {
	ta := newTestApp(t, true)
	expectContains(t, ta.do("GET", "/homilies/log", nil), "Registro", "Nenhuma sincronização")
}

func TestLibraryIsPaginatedOnTheServer(t *testing.T) {
	ta := newTestApp(t, true)
	ta.addNumbered(250)

	w := ta.do("GET", "/homilies", nil)
	expectContains(t, w, `<td class="num">0250</td>`, `<td class="num">0151</td>`, "página 1 de 3", "Próxima")
	if strings.Contains(w.Body.String(), `<td class="num">0150</td>`) {
		t.Fatal("a primeira página deveria parar no 151")
	}

	w = ta.do("GET", "/partials/homilies/library/results?page=3", nil)
	expectContains(t, w, `<td class="num">0050</td>`, `<td class="num">0001</td>`, "página 3 de 3", "Anterior")
	if strings.Contains(w.Body.String(), "Próxima") || strings.Contains(w.Body.String(), `<td class="num">0051</td>`) {
		t.Fatal("a última página tem só do 50 ao 1")
	}
}

// addNumbered põe n homilias na pasta, numeradas de 1 a n.
func (ta *testApp) addNumbered(n int) {
	for i := range n {
		ta.addFile(fmt.Sprintf("%04d - Homilia %d.mp4", i+1, i+1))
	}
}

func TestLibrarySearchAndPagesReuseTheLastRead(t *testing.T) {
	ta := newTestApp(t, true)
	ta.addNumbered(250)
	ta.do("GET", "/homilies", nil)
	ta.addFile("0251 - Homilia 251.mp4")

	w := ta.do("GET", "/partials/homilies/library/results?q=homilia+25&page=9", nil)
	expectContains(t, w, `<td class="num">0250</td>`, `<td class="num">0025</td>`, "2 de 250")
	if strings.Contains(w.Body.String(), `<td class="num">0125</td>`) {
		t.Fatal("a busca não deveria trazer o 125")
	}
	// Depois de uma ação, a tabela recarrega lendo a pasta de novo.
	expectContains(t, ta.do("GET", "/partials/homilies/library", nil), `<td class="num">0251</td>`)
}

func TestLibrarySearchFindsWhatTheRowShows(t *testing.T) {
	ta := newTestApp(t, true)
	ta.seedLibrary()
	ta.do("GET", "/homilies", nil)
	expectContains(t, ta.do("GET", "/partials/homilies/library/results?q=15/03/2024", nil), "1561", "1 de 4")
	expectContains(t, ta.do("GET", "/partials/homilies/library/results?q=pendente", nil), "Homilia travada", "1 de 4")
}

func TestLibraryIsReadAgainAfterASync(t *testing.T) {
	ta := newTestApp(t, true)
	ta.addNumbered(3)
	ta.do("GET", "/homilies", nil)
	ta.addFile("0004 - Homilia 4.mp4")

	if err := ta.app.Homilies.StartSync(context.Background(), false, nil); err != nil {
		t.Fatal(err)
	}
	ta.app.Homilies.Wait()
	expectContains(t, ta.do("GET", "/partials/homilies/library/results?page=1", nil), `<td class="num">0004</td>`)
}

func TestFailedSyncShowsTheReasonOnTheHomePage(t *testing.T) {
	ta := newTestApp(t, true)
	ta.youtube.playlist = ytdlp.Playlist{Declared: 100, Entries: []ytdlp.Entry{{ID: "x"}}}
	if err := ta.app.Homilies.StartSync(context.Background(), false, nil); err != nil {
		t.Fatal(err)
	}
	ta.app.Homilies.Wait()
	expectContains(t, ta.do("GET", "/", nil), "Listagem truncada", "Ver o registro")
	expectContains(t, ta.do("GET", "/homilies/log", nil), "Listagem truncada")
}

// newTestHomilies monta o acervo de teste: a pasta, a configuração e o estado.
func newTestHomilies(t *testing.T, youtube homilies.YouTube, configFile, dataDir, folder string) *homilies.Service {
	t.Helper()
	data, _ := json.Marshal(map[string]string{"destination_dir": folder, "data_dir": dataDir,
		"playlist_url": "https://www.youtube.com/playlist?list=PLatual12345"})
	for _, directory := range []string{folder, dataDir, filepath.Dir(configFile)} {
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(configFile, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return homilies.New(youtube, configFile, dataDir)
}

func TestAnchorDoesNotPreselectUntitledVideo(t *testing.T) {
	ta := newTestApp(t, true)
	ta.addFile("1650 - INHABITAÇÃO.mp4")
	ta.youtube.playlist = ytdlp.Playlist{Declared: 2, Entries: []ytdlp.Entry{{ID: "MjVexo4BH9E"}, {ID: "v2", Title: "INHABITAÇÃO"}}}
	html := ta.do("GET", "/partials/homilies/anchor-options", nil).Body.String()
	if strings.Contains(html, "checked") || strings.Contains(html, "MjVexo4BH9E") || !strings.Contains(html, `data-before="1"`) || !strings.Contains(html, "anchor-query") {
		t.Fatal(html)
	}
}
