package signing

import (
	"crypto/ed25519"
	"strings"
	"testing"
)

func TestSignatureBindsVersionAndContent(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(nil)
	other, _, _ := ed25519.GenerateKey(nil)
	hash := strings.Repeat("ab", 32)
	signature := Sign(private, "0.2.0", hash)
	if err := Verify(public, "0.2.0", strings.ToUpper(hash), signature+"\n"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"outra versão":     Verify(public, "0.3.0", hash, signature),
		"outro conteúdo":   Verify(public, "0.2.0", strings.Repeat("cd", 32), signature),
		"outra chave":      Verify(other, "0.2.0", hash, signature),
		"sem chave":        Verify(nil, "0.2.0", hash, signature),
		"sem assinatura":   Verify(public, "0.2.0", hash, ""),
		"lixo no lugar":    Verify(public, "0.2.0", hash, "???"),
		"assinatura curta": Verify(public, "0.2.0", hash, signature[:20]),
	} {
		if err == nil {
			t.Errorf("%s: aceitou", name)
		}
	}
}
