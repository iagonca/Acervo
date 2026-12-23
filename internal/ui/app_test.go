package ui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/events"
	"github.com/iagonca/Acervo/internal/install"
	"github.com/iagonca/Acervo/internal/modules/downloader"
	homiliesmodule "github.com/iagonca/Acervo/internal/modules/homilies"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/process"
	"github.com/iagonca/Acervo/internal/upgrade"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

type fakeSetup struct {
	snapshot SetupSnapshot
	started  bool
	legacy   install.Legacy
	migrated bool
}

func (f *fakeSetup) Snapshot() SetupSnapshot { return f.snapshot }
func (f *fakeSetup) StartInstall() error     { f.started = true; return nil }
func (f *fakeSetup) FindLegacy(context.Context) (install.Legacy, error) {
	if f.legacy.ProjectDir == "" {
		return install.Legacy{}, install.ErrNoLegacyInstall
	}
	return f.legacy, nil
}
func (f *fakeSetup) Migrate(context.Context, install.Legacy, bool) (MigrationResult, error) {
	f.migrated = true
	return MigrationResult{ConfigImported: true}, nil
}

type testApp struct {
	t         *testing.T
	app       *App
	server    *Server
	youtube   *fakeYouTube
	setup     *fakeSetup
	config    *config.Store
	layout    paths.Layout
	folder    string
	stateFile string
	opened    []string
	// ytdlpOutput é o que o yt-dlp falso escreve.
	ytdlpOutput string
}

func newTestApp(t *testing.T, setupCompleted bool) *testApp {
	t.Helper()
	root := t.TempDir()
	layout := paths.Layout{Root: root}
	store, _ := config.Open(filepath.Join(root, config.FileName))
	store.Update(func(c *config.Config) { c.SetupCompleted = setupCompleted })
	ta := &testApp{t: t, ytdlpOutput: "{}"}
	runner := &process.FakeRunner{Handler: func(process.Command) (process.Result, error) {
		return process.Result{Stdout: []byte(ta.ytdlpOutput)}, nil
	}}
	bus := &events.Bus{}

	fake := &fakeYouTube{}
	folder, dataDir := filepath.Join(root, "Homilias"), filepath.Join(root, "HomiliasSync")
	service := newTestHomilies(t, fake, layout.HomiliesConfig(), dataDir, folder)
	home := homiliesmodule.New(homiliesmodule.Deps{Service: service, Config: store, Bus: bus})
	home.RefreshStatus()
	t.Cleanup(home.Wait)
	youtube := ytdlp.Client{Runner: runner, Tools: func() (ytdlp.Tools, error) { return ytdlp.Tools{Program: "yt-dlp"}, nil }}
	queue := downloader.New(downloader.Deps{YtDlp: youtube, Layout: layout, Config: store, Bus: bus})
	manager := upgrade.New(upgrade.Deps{Layout: layout, Config: store, Bus: bus, Version: "dev"})

	server, err := NewServer(bus, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.listener.Close() })
	ta.server, ta.youtube, ta.setup, ta.config = server, fake, &fakeSetup{}, store
	ta.layout, ta.folder, ta.stateFile = layout, folder, filepath.Join(dataDir, "state.json")
	ta.app, err = Register(Deps{
		Server: server, Homilies: home, Downloader: queue, Upgrade: manager,
		Config: store, Setup: ta.setup, Version: "0.1.0-teste",
		PickFolder: func(title, initial string) (string, error) { return "/escolhida", nil },
		OpenPath:   func(path string) error { ta.opened = append(ta.opened, path); return nil },
		Reveal:     func(path string) error { ta.opened = append(ta.opened, "reveal:"+path); return nil },
		Restart:    func() error { return nil },
		Uninstall:  func() error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return ta
}

// do faz um pedido com sessão válida, como o navegador faria.
func (ta *testApp) do(method, path string, form url.Values) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, path, body)
	r.Host = ta.server.host
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: ta.server.secret})
	if method == "POST" {
		r.Header.Set("Origin", ta.server.base())
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("HX-Request", "true")
	}
	w := httptest.NewRecorder()
	ta.server.Handler().ServeHTTP(w, r)
	return w
}

func expectContains(t *testing.T, w *httptest.ResponseRecorder, fragments ...string) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("código %d: %s", w.Code, w.Body.String())
	}
	for _, fragment := range fragments {
		if !strings.Contains(w.Body.String(), fragment) {
			t.Errorf("faltou %q na página", fragment)
		}
	}
}

func TestHomeShowsTheLatestHomily(t *testing.T) {
	ta := newTestApp(t, true)
	ta.seedLibrary()
	w := ta.do("GET", "/", nil)
	expectContains(t, w, "1562", ">Y</h2>", "quinta-feira da 17ª semana do Tempo Comum", "season-ordinary",
		"1 homilia não pôde ser baixada", "2 homilias na pasta", "Sincronizar agora")
	if strings.Contains(w.Body.String(), "style=") {
		t.Error("a página tem atributo style, que a CSP bloqueia")
	}
}

func TestProblemAppearsOnEveryPage(t *testing.T) {
	ta := newTestApp(t, true)
	ta.app.Problem = "o config.json <ilegível>"
	for _, page := range []string{"/", "/homilies", "/downloads", "/settings", "/setup/migration"} {
		expectContains(t, ta.do("GET", page, nil), "o config.json &lt;ilegível&gt;")
	}
}

func TestHomeRedirectsToSetupUntilCompleted(t *testing.T) {
	ta := newTestApp(t, false)
	w := ta.do("GET", "/", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/setup" {
		t.Fatalf("esperava ir para o assistente: %d %s", w.Code, w.Header().Get("Location"))
	}
}

func TestPickFolderReturnsThePath(t *testing.T) {
	ta := newTestApp(t, true)
	w := ta.do("POST", "/dialog/folder", url.Values{"initial": {"/x"}})
	expectContains(t, w, `"path":"/escolhida"`)
}

func TestOpenPathOnlyInsideAppFolders(t *testing.T) {
	ta := newTestApp(t, true)
	if w := ta.do("POST", "/open", url.Values{"path": {filepath.Join(ta.folder, "1562 - X.mp4")}}); w.Code != http.StatusNoContent {
		t.Fatalf("arquivo da pasta das homilias deveria abrir: %d %s", w.Code, w.Body.String())
	}
	w := ta.do("POST", "/open", url.Values{"path": {"/etc/passwd"}})
	if !strings.Contains(w.Body.String(), "não pertence") || len(ta.opened) != 1 {
		t.Fatalf("abriu caminho de fora: %v", ta.opened)
	}
}

func TestOpenPathRefusesProgramsAndShortcuts(t *testing.T) {
	ta := newTestApp(t, true)
	for _, name := range []string{"fatura.exe", "x.lnk", "x.url", "1562 - X.mp4.bat", "x.html"} {
		w := ta.do("POST", "/open", url.Values{"path": {filepath.Join(ta.folder, name)}})
		if !strings.Contains(w.Body.String(), "só abre vídeos") || len(ta.opened) != 0 {
			t.Fatalf("abriu %s", name)
		}
	}
}

func TestRedirectOnlyToLocalPaths(t *testing.T) {
	ta := newTestApp(t, true)
	for next, want := range map[string]string{
		"/homilies":         "/homilies",
		"//evil.example":    "/",
		"https://evil.test": "/",
		"/\\evil.example":   "/",
		"/\t/evil.example":  "/",
	} {
		w := ta.do("POST", "/homilies/destination", url.Values{"destination_dir": {filepath.Join(ta.layout.Root, "H")}, "next": {next}})
		if got := w.Header().Get("HX-Redirect"); got != want {
			t.Errorf("next=%q levou a %q, queria %q", next, got, want)
		}
	}
}
