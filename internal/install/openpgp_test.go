package install

import (
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"os"
	"slices"
	"testing"
)

// Os arquivos de testdata são os da versão 2026.12.12, como o projeto os
// publicou.
func officialSignature(t testing.TB) (sums, signature []byte) {
	t.Helper()
	sums, err := os.ReadFile("testdata/SHA2-256SUMS")
	if err != nil {
		t.Fatal(err)
	}
	signature, err = os.ReadFile("testdata/SHA2-256SUMS.sig")
	if err != nil {
		t.Fatal(err)
	}
	return sums, signature
}

func TestOfficialYtDlpSignature(t *testing.T) {
	sums, signature := officialSignature(t)
	if err := VerifyYtDlpSignature(sums, signature); err != nil {
		t.Fatal(err)
	}
	if VerifyYtDlpSignature(append(slices.Clone(sums), ' '), signature) == nil {
		t.Fatal("aceitou uma lista alterada")
	}
	// Todo byte conta, menos os campos livres e o começo do hash, que o formato
	// deixa fora da assinatura.
	signedLength := 3 + 6 + int(binary.BigEndian.Uint16(signature[7:]))
	freeEnd := signedLength + 2 + int(binary.BigEndian.Uint16(signature[signedLength:])) + 4
	for i := range signature {
		if i >= signedLength && i < freeEnd {
			continue
		}
		changed := slices.Clone(signature)
		changed[i] ^= 1
		if VerifyYtDlpSignature(sums, changed) == nil {
			t.Fatalf("aceitou a assinatura com o byte %d trocado", i)
		}
	}
	for size := range signature {
		if VerifyYtDlpSignature(sums, signature[:size]) == nil {
			t.Fatalf("aceitou uma assinatura de %d bytes", size)
		}
	}
}

func TestYtDlpKeyHasTheOfficialFingerprint(t *testing.T) {
	block, _ := pem.Decode(ytdlpKey)
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	key := parsed.(*rsa.PublicKey)
	number := func(packet []byte, n *big.Int) []byte {
		return append(binary.BigEndian.AppendUint16(packet, uint16(n.BitLen())), n.Bytes()...)
	}
	// Versão 4, data de criação da chave (27/02/2023) e RSA.
	packet := []byte{4, 0x63, 0xfb, 0xf0, 0x2e, 1}
	packet = number(number(packet, key.N), big.NewInt(int64(key.E)))
	sum := sha1.Sum(append(binary.BigEndian.AppendUint16([]byte{0x99}, uint16(len(packet))), packet...))
	if got := hex.EncodeToString(sum[:]); got != "ac0cbbe6848d6a873464af4e57cf65933b5a7581" {
		t.Fatalf("impressão digital = %s", got)
	}
}

func FuzzVerifyOpenPGP(f *testing.F) {
	sums, signature := officialSignature(f)
	f.Add(signature)
	f.Fuzz(func(t *testing.T, candidate []byte) {
		// Só interessa não quebrar com uma entrada qualquer.
		_ = VerifyYtDlpSignature(sums, candidate)
	})
}
