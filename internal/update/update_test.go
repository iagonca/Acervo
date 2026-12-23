package update

import (
	"context"
	"crypto/ed25519"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/atomicfile"
	"github.com/iagonca/Acervo/internal/components"
	"github.com/iagonca/Acervo/internal/signing"
)

func TestParseVersionAndCompare(t *testing.T) {
	a, _ := ParseVersion("v2.0.10")
	b, _ := ParseVersion("2.0.9")
	if !a.Newer(b) || b.Newer(a) || a.Compare(a) != 0 {
		t.Fatalf("comparação errada entre %v e %v", a, b)
	}
	for _, bad := range []string{"2.0", "2.0.0-beta", "v2.x.0", "", "-1.0.0"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("ParseVersion(%q) deveria falhar", bad)
		}
	}
}

// -- autoatualização do executável -----------------------------------------

// staged deixa uma versão nova à espera da troca.
func staged(t *testing.T) (SelfUpdate, ed25519.PrivateKey) {
	t.Helper()
	public, private, _ := ed25519.GenerateKey(nil)
	self := SelfUpdate{ExePath: filepath.Join(t.TempDir(), "Acervo.exe"), Version: "0.1.0", Key: public}
	os.WriteFile(self.ExePath, []byte("v1"), 0o755)
	stage(t, self, private, "0.2.0", "v2")
	return self, private
}

func stage(t *testing.T, self SelfUpdate, private ed25519.PrivateKey, version, content string) {
	t.Helper()
	os.WriteFile(self.newPath(), []byte(content), 0o755)
	hash, _ := components.SHA256File(self.newPath())
	atomicfile.WriteJSON(self.pendingPath(), pending{version, signing.Sign(private, version, hash)})
}

func TestSelfUpdateSwapAndRevert(t *testing.T) {
	self, _ := staged(t)
	if err := self.Swap(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(self.ExePath); string(data) != "v2" {
		t.Fatal("a versão nova não está no lugar")
	}
	if err := self.Revert(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(self.ExePath); string(data) != "v1" {
		t.Fatal("o revert não trouxe a versão anterior")
	}
}

func TestSwapChecksTheFileAgain(t *testing.T) {
	for name, tamper := range map[string]func(SelfUpdate, ed25519.PrivateKey){
		"trocado no disco":       func(s SelfUpdate, _ ed25519.PrivateKey) { os.WriteFile(s.newPath(), []byte("falso"), 0o755) },
		"sem os dados":           func(s SelfUpdate, _ ed25519.PrivateKey) { os.Remove(s.pendingPath()) },
		"versão antiga assinada": func(s SelfUpdate, key ed25519.PrivateKey) { stage(t, s, key, "0.0.9", "v0") },
		"a mesma versão":         func(s SelfUpdate, key ed25519.PrivateKey) { stage(t, s, key, "0.1.0", "v1b") },
	} {
		self, private := staged(t)
		tamper(self, private)
		if err := self.Swap(); err == nil {
			t.Errorf("%s: trocou", name)
		}
		if data, _ := os.ReadFile(self.ExePath); string(data) != "v1" {
			t.Errorf("%s: o executável atual foi mexido", name)
		}
		if self.Pending() != "" {
			t.Errorf("%s: continua à espera", name)
		}
	}
}

func TestSelfUpdateHealthMarker(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "Acervo.exe")
	self := SelfUpdate{ExePath: exe}

	if self.WaitHealthy(context.Background(), 30*time.Millisecond, 5*time.Millisecond) {
		t.Fatal("sem sinal, não poderia considerar saudável")
	}
	go func() {
		time.Sleep(10 * time.Millisecond)
		self.MarkHealthy()
	}()
	if !self.WaitHealthy(context.Background(), time.Second, 5*time.Millisecond) {
		t.Fatal("o sinal da versão nova não foi percebido")
	}
}

func TestSwapWithoutNewVersionFailsAndKeepsCurrent(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "Acervo.exe")
	os.WriteFile(exe, []byte("v1"), 0o755)
	if err := (SelfUpdate{ExePath: exe}).Swap(); err == nil {
		t.Fatal("trocou sem ter versão nova")
	}
	if data, _ := os.ReadFile(exe); string(data) != "v1" {
		t.Fatal("o executável atual foi mexido")
	}
}
