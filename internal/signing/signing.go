// Package signing assina e confere as versões do Acervo.
//
// A chave privada fica só no Mac de quem publica (ver cmd/sign). Aqui está a
// pública: sem uma assinatura que ela confirme, o app não instala uma versão
// nova, mesmo que ela venha do repositório certo.
package signing

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"errors"
	"strings"
)

//go:embed public_key.txt
var publicKey string

// ErrInvalid indica um arquivo que não foi assinado com a chave do Acervo.
var ErrInvalid = errors.New("a assinatura da versão não confere")

// PublicKey devolve a chave pública embutida, ou nil se ainda não houver uma.
func PublicKey() ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKey))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil
	}
	return key
}

// message junta a versão ao conteúdo: uma versão antiga e vulnerável, assinada
// de verdade, não pode ser publicada de novo com um número maior.
func message(version, sha256 string) []byte {
	return []byte("Acervo " + version + " " + strings.ToLower(sha256))
}

// Sign assina o SHA-256 (em hexadecimal) do executável de uma versão X.Y.Z.
func Sign(key ed25519.PrivateKey, version, sha256 string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, message(version, sha256)))
}

// Verify confere uma assinatura feita por Sign. Sem chave, recusa tudo.
func Verify(key ed25519.PublicKey, version, sha256, signature string) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, message(version, sha256), raw) {
		return ErrInvalid
	}
	return nil
}
