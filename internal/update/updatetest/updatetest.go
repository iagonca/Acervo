// Package updatetest imita as releases públicas do GitHub, para os testes.
package updatetest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type release struct {
	tag       string
	published time.Time
	assets    map[string][]byte
}

// Server responde à consulta da última versão e aos downloads dos anexos.
type Server struct {
	*httptest.Server
	mu       sync.Mutex
	releases map[string][]release
	requests []*http.Request
}

// New abre o servidor, que fecha no fim do teste.
func New(t *testing.T) *Server {
	s := &Server{releases: map[string][]release{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Publish acrescenta uma versão a um repositório ("dono/nome"), com data de um
// mês atrás.
func (s *Server) Publish(repository, tag string, assets map[string][]byte) {
	s.PublishAt(repository, tag, time.Now().AddDate(0, -1, 0), assets)
}

// PublishAt é o Publish com a data da publicação.
func (s *Server) PublishAt(repository, tag string, published time.Time, assets map[string][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releases[repository] = append([]release{{tag, published, assets}}, s.releases[repository]...)
}

// Requests devolve os pedidos recebidos.
func (s *Server) Requests() []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// Downloads conta quantas vezes um anexo foi baixado.
func (s *Server) Downloads(name string) int {
	count := 0
	for _, request := range s.Requests() {
		if strings.HasSuffix(request.URL.Path, "/"+name) {
			count++
		}
	}
	return count
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r)
	for repository, releases := range s.releases {
		switch r.URL.Path {
		case "/repos/" + repository + "/releases/latest":
			json.NewEncoder(w).Encode(s.describe(repository, releases[0]))
			return
		case "/repos/" + repository + "/releases":
			list := []any{}
			for _, release := range releases {
				list = append(list, s.describe(repository, release))
			}
			json.NewEncoder(w).Encode(list)
			return
		}
		for _, release := range releases {
			name, ok := strings.CutPrefix(r.URL.Path, "/"+repository+"/"+release.tag+"/")
			if data, exists := release.assets[name]; ok && exists {
				w.Write(data)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func (s *Server) describe(repository string, release release) map[string]any {
	assets := []map[string]string{}
	for name := range release.assets {
		assets = append(assets, map[string]string{"name": name,
			"browser_download_url": s.URL + "/" + repository + "/" + release.tag + "/" + name})
	}
	return map[string]any{"tag_name": release.tag, "published_at": release.published, "assets": assets}
}

// Checksum é uma linha no formato do sha256sum.
func Checksum(name string, data []byte) []byte {
	sum := sha256.Sum256(data)
	return []byte(hex.EncodeToString(sum[:]) + "  " + name + "\n")
}
