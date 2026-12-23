package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/signing"
	"github.com/iagonca/Acervo/internal/update/updatetest"
)

func client(server *updatetest.Server) *Client {
	c := NewClient("iagonca", "Acervo")
	c.BaseURL, c.HTTP = server.URL, server.Client()
	return c
}

func signed(private ed25519.PrivateKey, version, content string) map[string][]byte {
	sum := sha256.Sum256([]byte(content))
	return map[string][]byte{AppAsset: []byte(content),
		AppAsset + ".sig": []byte(signing.Sign(private, version, hex.EncodeToString(sum[:])) + "\n")}
}

func fetchLatest(t *testing.T, server *updatetest.Server, self SelfUpdate) error {
	t.Helper()
	c := client(server)
	release, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c.FetchUpdate(context.Background(), release, strings.TrimPrefix(release.TagName, "v"), self)
}

func TestFetchUpdateAcceptsOnlyWhatTheKeySigned(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	good := signed(private, "0.2.0", "programa")
	for name, c := range map[string]struct {
		assets map[string][]byte
		ok     bool
	}{
		"boa":             {good, true},
		"sem assinatura":  {map[string][]byte{AppAsset: good[AppAsset]}, false},
		"adulterada":      {map[string][]byte{AppAsset: []byte("outro"), AppAsset + ".sig": good[AppAsset+".sig"]}, false},
		"de outra chave":  {signed(other, "0.2.0", "programa"), false},
		"de outra versão": {signed(private, "0.1.5", "programa"), false},
	} {
		server := updatetest.New(t)
		server.Publish("iagonca/Acervo", "v0.2.0", c.assets)
		self := SelfUpdate{ExePath: filepath.Join(t.TempDir(), "Acervo.exe"), Version: "0.1.0", Key: public}
		err := fetchLatest(t, server, self)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
		if c.ok != (self.Pending() == "0.2.0") {
			t.Errorf("%s: à espera = %q", name, self.Pending())
		}
		if left, _ := os.ReadDir(filepath.Dir(self.ExePath)); !c.ok && len(left) != 0 {
			t.Errorf("%s: sobrou %v em disco", name, left)
		}
		for _, request := range server.Requests() {
			if request.Header.Get("Authorization") != "" {
				t.Fatal("o app não tem mais login para mandar")
			}
		}
	}
}

func TestAppWithoutAKeyInstallsNothing(t *testing.T) {
	_, private, _ := ed25519.GenerateKey(nil)
	server := updatetest.New(t)
	server.Publish("iagonca/Acervo", "v0.2.0", signed(private, "0.2.0", "programa"))
	if err := fetchLatest(t, server, SelfUpdate{ExePath: filepath.Join(t.TempDir(), "Acervo.exe"), Version: "0.1.0"}); err == nil {
		t.Fatal("instalou sem ter como conferir")
	}
}

func TestLatestExplainsTheFailure(t *testing.T) {
	for status, want := range map[int]error{
		http.StatusNotFound: ErrNoRelease, http.StatusForbidden: ErrRateLimited, http.StatusTooManyRequests: ErrRateLimited,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		c := NewClient("iagonca", "Acervo")
		c.BaseURL, c.HTTP = server.URL, server.Client()
		if _, err := c.Latest(context.Background()); !errors.Is(err, want) {
			t.Errorf("%d: esperava %v, veio %v", status, want, err)
		}
		server.Close()
	}
}
