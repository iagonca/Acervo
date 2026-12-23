package install

import (
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	_ "embed"
	"encoding/binary"
	"encoding/pem"
	"errors"
)

// ytdlpKey é a chave com que o projeto do yt-dlp assina as versões, tirada do
// public.key do repositório dele e gravada em PEM. A impressão digital é
// AC0CBBE6848D6A873464AF4E57CF65933B5A7581.
//
//go:embed ytdlp_public_key.txt
var ytdlpKey []byte

var errBadSignature = errors.New("a assinatura do yt-dlp não confere")

// VerifyYtDlpSignature confere a assinatura do projeto do yt-dlp sobre data.
func VerifyYtDlpSignature(data, signature []byte) error {
	block, _ := pem.Decode(ytdlpKey)
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return err
	}
	return verifyOpenPGP(key.(*rsa.PublicKey), data, signature)
}

// verifyOpenPGP confere uma assinatura avulsa do gpg (RFC 4880, 5.2.3). Só
// aceita a forma que o yt-dlp publica, de um único pacote: versão 4, sobre um
// arquivo binário, com RSA. Qualquer outra é recusada.
//
//	0x89 | tamanho (2) | 4 | 0 | 1 | hash | tamanho (2) + campos assinados
//	     | tamanho (2) + campos livres | início do hash (2) | bits (2) | RSA
func verifyOpenPGP(key *rsa.PublicKey, data, signature []byte) error {
	if len(signature) < 3 || signature[0] != 0x89 || int(binary.BigEndian.Uint16(signature[1:])) != len(signature)-3 {
		return errBadSignature
	}
	body := signature[3:]
	if len(body) < 6 || body[0] != 4 || body[1] != 0 || body[2] != 1 {
		return errBadSignature
	}
	hash, known := map[byte]crypto.Hash{8: crypto.SHA256, 10: crypto.SHA512}[body[3]]
	signedLength := 6 + int(binary.BigEndian.Uint16(body[4:]))
	if !known || len(body) < signedLength+2 {
		return errBadSignature
	}
	signed, rest := body[:signedLength], body[signedLength:]
	freeLength := 2 + int(binary.BigEndian.Uint16(rest))
	if len(rest) < freeLength+4 {
		return errBadSignature
	}
	number := rest[freeLength+4:]
	if len(number) > key.Size() {
		return errBadSignature
	}
	// O gpg corta os zeros da frente do número, e o RSA os quer de volta.
	padded := make([]byte, key.Size())
	copy(padded[len(padded)-len(number):], number)

	digest := hash.New()
	digest.Write(data)
	digest.Write(signed)
	digest.Write(binary.BigEndian.AppendUint32([]byte{4, 0xff}, uint32(len(signed))))
	if rsa.VerifyPKCS1v15(key, hash, digest.Sum(nil), padded) != nil {
		return errBadSignature
	}
	return nil
}
