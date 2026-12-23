package ui

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/events"
)

func newTestServer(t *testing.T) (*Server, *events.Bus) {
	t.Helper()
	bus := &events.Bus{}
	server, err := NewServer(bus, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.listener.Close() })
	server.Handle("GET /hello", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("olá")) })
	server.Handle("POST /action", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("feito")) })
	return server, bus
}

func request(server *Server, method, path string, prepare func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Host = server.host
	if prepare != nil {
		prepare(r)
	}
	w := httptest.NewRecorder()
	server.Handler().ServeHTTP(w, r)
	return w
}

func withSession(server *Server) func(*http.Request) {
	return func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: server.secret})
	}
}

func TestWithoutSessionNothingAnswers(t *testing.T) {
	server, _ := newTestServer(t)
	w := request(server, "GET", "/hello", nil)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "Abra pelo ícone") {
		t.Fatalf("sem sessão: %d %s", w.Code, w.Body.String())
	}
	if w := request(server, "GET", "/static/htmx.min.js", nil); w.Code != http.StatusForbidden {
		t.Fatalf("arquivos estáticos também exigem sessão: %d", w.Code)
	}
}

func TestSecretInURLBecomesCookieAndIsRemoved(t *testing.T) {
	server, _ := newTestServer(t)
	w := request(server, "GET", "/hello?s="+server.secret+"&tab=queue", nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("esperava redirecionamento, veio %d", w.Code)
	}
	if location := w.Header().Get("Location"); location != "/hello?tab=queue" {
		t.Fatalf("o segredo deveria sair da URL: %s", location)
	}
	cookie := w.Result().Cookies()[0]
	if cookie.Value != server.secret || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie inseguro: %+v", cookie)
	}
}

func TestWrongSecretIsRejected(t *testing.T) {
	server, _ := newTestServer(t)
	if w := request(server, "GET", "/hello?s=errado", nil); w.Code != http.StatusForbidden {
		t.Fatalf("segredo errado aceito: %d", w.Code)
	}
	w := request(server, "GET", "/hello", func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "errado"})
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("cookie errado aceito: %d", w.Code)
	}
}

func TestSessionOpensPagesAndSetsSecurityHeaders(t *testing.T) {
	server, _ := newTestServer(t)
	w := request(server, "GET", "/hello", withSession(server))
	if w.Code != http.StatusOK || w.Body.String() != "olá" {
		t.Fatalf("com sessão: %d %s", w.Code, w.Body.String())
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Fatalf("CSP fraca: %s", csp)
	}
	if w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("faltou X-Frame-Options")
	}
}

func TestForeignHostIsRejected(t *testing.T) {
	// DNS rebinding: um domínio qualquer apontando para 127.0.0.1.
	server, _ := newTestServer(t)
	_, port, _ := strings.Cut(server.host, ":")
	for _, host := range []string{"evil.example:" + port, "127.0.0.1:" + port, "localhost:" + port} {
		w := request(server, "GET", "/hello", func(r *http.Request) {
			withSession(server)(r)
			r.Host = host
		})
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s aceito: %d", host, w.Code)
		}
	}
}

func TestPostRequiresSameOrigin(t *testing.T) {
	server, _ := newTestServer(t)
	cases := []struct {
		name    string
		headers map[string]string
		allowed bool
	}{
		{"mesma origem", map[string]string{"Origin": server.base()}, true},
		{"localhost", map[string]string{"Origin": "http://localhost"}, false},
		{"sem Origin, mesma origem pelo Fetch Metadata", map[string]string{"Sec-Fetch-Site": "same-origin"}, true},
		{"outro site", map[string]string{"Origin": "https://evil.example"}, false},
		{"outra porta", map[string]string{"Origin": "http://127.0.0.1:1"}, false},
		{"sem nenhum cabeçalho", nil, false},
	}
	for _, c := range cases {
		w := request(server, "POST", "/action", func(r *http.Request) {
			withSession(server)(r)
			for name, value := range c.headers {
				r.Header.Set(name, value)
			}
		})
		if allowed := w.Code == http.StatusOK; allowed != c.allowed {
			t.Errorf("%s: código %d", c.name, w.Code)
		}
	}
}

func TestURLCarriesTheSecret(t *testing.T) {
	server, _ := newTestServer(t)
	if got := server.URL("/downloads"); got != server.base()+"/downloads?s="+server.secret {
		t.Fatalf("URL = %s", got)
	}
}

func TestEventsStreamForwardsTopics(t *testing.T) {
	server, bus := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go server.Serve(ctx)

	req, _ := http.NewRequestWithContext(ctx, "GET", "http://"+server.listener.Addr().String()+"/events", nil)
	req.Host = server.host
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: server.secret})
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("content-type = %s", response.Header.Get("Content-Type"))
	}

	go func() {
		time.Sleep(50 * time.Millisecond)
		for i := 0; i < 20; i++ {
			bus.Publish("downloader", i) // rajada vira um só aviso
		}
	}()
	reader := bufio.NewReader(response.Body)
	line, err := reader.ReadString('\n')
	if err != nil || line != "event: downloader\n" {
		t.Fatalf("primeira linha = %q, %v", line, err)
	}
}

func TestHugeBodyIsRejected(t *testing.T) {
	server, _ := newTestServer(t)
	w := request(server, "POST", "/action", func(r *http.Request) {
		withSession(server)(r)
		r.Header.Set("Origin", server.base())
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Body = io.NopCloser(strings.NewReader("x=" + strings.Repeat("a", maxBody)))
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("código = %d", w.Code)
	}
}

func TestSessionCookieDoesNotReachOtherLocalServers(t *testing.T) {
	server, _ := newTestServer(t)
	jar, _ := cookiejar.New(nil)
	own, _ := url.Parse(server.base())
	jar.SetCookies(own, request(server, "GET", "/?s="+server.secret, nil).Result().Cookies())
	if len(jar.Cookies(own)) != 1 {
		t.Fatal("a sessão não abriu")
	}
	for _, other := range []string{"http://127.0.0.1:1/", "http://localhost:1/", "http://outro.localhost:1/"} {
		address, _ := url.Parse(other)
		if len(jar.Cookies(address)) != 0 {
			t.Errorf("o cookie iria para %s", other)
		}
	}
}
