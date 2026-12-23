// Package ui é a interface do app: páginas HTML servidas em 127.0.0.1 e
// abertas no navegador padrão, com htmx para as ações e SSE para o que muda
// sozinho (fila de downloads, log da sincronização, instalação).
//
// Segurança. O servidor só escuta no loopback, mas qualquer página aberta no
// navegador poderia tentar falar com ele. Por isso:
//
//   - a bandeja abre a interface com um segredo na URL (?s=...), trocado a
//     cada início do app, que vira um cookie HttpOnly e SameSite=Strict;
//     sem o cookie, nada responde;
//   - o endereço é um nome sorteado a cada início (<sorteio>.localhost, que
//     os navegadores resolvem para o próprio computador). Cookies ignoram a
//     porta: em 127.0.0.1, o navegador entregaria o da sessão a qualquer
//     outro programa que servisse uma página local;
//   - o Host precisa ser exatamente esse, o que barra DNS rebinding;
//   - pedidos que mudam algo (POST) precisam vir da própria origem;
//   - a CSP só permite scripts e estilos servidos pelo próprio app.
package ui

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/iagonca/Acervo/internal/events"
)

const sessionCookie = "acervo_session"

// maxBody é o tamanho máximo de um pedido. O maior legítimo é uma lista de
// links.
const maxBody = 1 << 20

// Server é o servidor HTTP da interface.
type Server struct {
	mux      *http.ServeMux
	listener net.Listener
	secret   string
	host     string // nome e porta
	bus      *events.Bus
	log      func(string)
}

// NewServer abre a porta (aleatória, só no loopback) e gera o segredo.
func NewServer(bus *events.Bus, log func(string)) (*Server, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("abrir a porta da interface: %w", err)
	}
	random := make([]byte, 40)
	if _, err := rand.Read(random); err != nil {
		listener.Close()
		return nil, err
	}
	if log == nil {
		log = func(string) {}
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	s := &Server{
		mux:      http.NewServeMux(),
		listener: listener,
		secret:   hex.EncodeToString(random[8:]),
		host:     hex.EncodeToString(random[:8]) + ".localhost:" + port,
		bus:      bus,
		log:      log,
	}
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", staticHandler()))
	s.mux.HandleFunc("GET /events", s.serveEvents)
	return s, nil
}

// Handle registra uma rota (padrões do net/http, ex.: "POST /downloads").
func (s *Server) Handle(pattern string, handler http.HandlerFunc) {
	s.mux.HandleFunc(pattern, handler)
}

// base é a origem da interface.
func (s *Server) base() string { return "http://" + s.host }

// URL é o endereço para abrir no navegador, com o segredo da sessão.
func (s *Server) URL(path string) string {
	if path == "" {
		path = "/"
	}
	return s.base() + path + "?s=" + s.secret
}

// Serve atende até ctx acabar.
func (s *Server) Serve(ctx context.Context) error {
	server := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		server.Shutdown(shutdownCtx)
	}()
	err := server.Serve(s.listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Close solta a porta de um servidor que não vai chegar a servir.
func (s *Server) Close() error { return s.listener.Close() }

// Handler é o roteador com as proteções na frente.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		if r.Host != s.host {
			http.Error(w, "endereço não permitido", http.StatusForbidden)
			return
		}
		if given := r.URL.Query().Get("s"); given != "" {
			s.startSession(w, r, given)
			return
		}
		if !s.hasSession(r) {
			writeNoSession(w)
			return
		}
		if isUnsafe(r.Method) && !s.sameOrigin(r) {
			http.Error(w, "origem não permitida", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "pedido inválido ou grande demais", http.StatusBadRequest)
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

func setSecurityHeaders(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Content-Security-Policy",
		"default-src 'self'; script-src 'self'; style-src 'self'; "+
			"img-src 'self' data: https://i.ytimg.com; connect-src 'self'; "+
			"frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Cross-Origin-Opener-Policy", "same-origin")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Cache-Control", "no-store")
}

func (s *Server) matchesSecret(value string) bool {
	return subtle.ConstantTimeCompare([]byte(value), []byte(s.secret)) == 1
}

// startSession troca o segredo da URL pelo cookie e redireciona para a
// mesma página sem o segredo, para ele não ficar no histórico.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, given string) {
	if !s.matchesSecret(given) {
		writeNoSession(w)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    s.secret,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	clean := *r.URL
	query := clean.Query()
	query.Del("s")
	clean.RawQuery = query.Encode()
	clean.Scheme, clean.Host = "", ""
	http.Redirect(w, r, clean.String(), http.StatusSeeOther)
}

func (s *Server) hasSession(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookie)
	return err == nil && s.matchesSecret(cookie.Value)
}

func isUnsafe(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// sameOrigin aceita o pedido se o navegador disser que ele vem da própria
// interface. Navegadores atuais mandam Origin em todo POST.
func (s *Server) sameOrigin(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		return origin == s.base()
	}
	return r.Header.Get("Sec-Fetch-Site") == "same-origin"
}

func writeNoSession(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	fmt.Fprint(w, `<!doctype html><html lang="pt-BR"><meta charset="utf-8"><title>Acervo</title>`+
		`<body style="font-family:sans-serif;max-width:32rem;margin:4rem auto;padding:0 1rem">`+
		`<h1>Abra pelo ícone do Acervo</h1><p>Por segurança, esta página só abre pelo `+
		`ícone do Acervo na bandeja do Windows (perto do relógio) ou pelo atalho no Menu Iniciar.</p></body></html>`)
}

// serveEvents repassa os avisos do barramento por Server-Sent Events. Cada
// aviso tem o nome do tópico como evento; a página rebusca o trecho que
// depende dele.
func (s *Server) serveEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming não suportado", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	channel, cancel := s.bus.Subscribe()
	defer cancel()
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	// Avisos em rajada (progresso de download) são juntados: no máximo um
	// por tópico a cada 300 ms, para não afogar o navegador.
	pending := map[string]bool{}
	flush := time.NewTicker(300 * time.Millisecond)
	defer flush.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case event, open := <-channel:
			if !open {
				return
			}
			pending[event.Topic] = true
		case <-flush.C:
			if len(pending) == 0 {
				continue
			}
			for topic := range pending {
				fmt.Fprintf(w, "event: %s\ndata: %d\n\n", sanitizeTopic(topic), time.Now().UnixMilli())
			}
			pending = map[string]bool{}
			flusher.Flush()
		case <-heartbeat.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func sanitizeTopic(topic string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ':' {
			return -1
		}
		return r
	}, topic)
}
