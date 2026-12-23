// Comando sign guarda a chave que assina as versões do Acervo e assina com ela.
// Roda no Mac de quem publica, e a chave privada fica só no Acesso às Chaves.
//
//	go run ./cmd/sign keygen               cria a chave, uma única vez
//	go run ./cmd/sign X.Y.Z Acervo.exe     mostra a assinatura de uma versão
//
// Só usa a biblioteca padrão, para nenhum código de terceiros chegar perto da
// chave.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/iagonca/Acervo/internal/signing"
)

const (
	security      = "/usr/bin/security"
	keychainName  = "Acervo: chave de assinatura"
	publicKeyFile = "internal/signing/public_key.txt"
)

func main() {
	var err error
	switch {
	case len(os.Args) == 2 && os.Args[1] == "keygen":
		err = generate()
	case len(os.Args) == 3:
		err = sign(os.Args[1], os.Args[2])
	default:
		err = errors.New("uso: sign keygen | sign X.Y.Z Acervo.exe")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func generate() error {
	if err := exec.Command(security, "find-generic-password", "-s", keychainName).Run(); err == nil {
		return errors.New("já existe uma chave no Acesso às Chaves; uma nova invalidaria os apps instalados")
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	// O comando vai pela entrada padrão, porque os argumentos de um programa
	// ficam visíveis para os outros. Com -T vazio, nenhum programa lê a chave
	// sem o macOS pedir a senha.
	command := exec.Command(security, "-i")
	command.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -a acervo -s %q -T \"\" -w %s\n",
		keychainName, base64.StdEncoding.EncodeToString(private.Seed())))
	if output, err := command.CombinedOutput(); err != nil {
		return fmt.Errorf("guardar a chave: %w: %s", err, output)
	}
	if err := exec.Command(security, "find-generic-password", "-s", keychainName).Run(); err != nil {
		return errors.New("a chave não foi guardada no Acesso às Chaves")
	}
	if err := os.WriteFile(publicKeyFile, []byte(base64.StdEncoding.EncodeToString(public)+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Printf("Chave guardada no Acesso às Chaves como %q.\nA parte pública está em %s: faça o commit dela.\n", keychainName, publicKeyFile)
	return nil
}

func sign(version, file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	output, err := exec.Command(security, "find-generic-password", "-s", keychainName, "-w").Output()
	if err != nil {
		return errors.New("a chave não foi lida do Acesso às Chaves")
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(output)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("a chave guardada no Acesso às Chaves está estragada")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	signature := signing.Sign(ed25519.NewKeyFromSeed(seed), version, hash)
	// Uma assinatura que os apps recusariam não pode ser publicada.
	if err := signing.Verify(signing.PublicKey(), version, hash, signature); err != nil {
		return fmt.Errorf("a chave guardada não é o par de %s: %w", publicKeyFile, err)
	}
	fmt.Println(signature)
	return nil
}
