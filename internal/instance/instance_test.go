package instance

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSecondAcquireFailsUntilReleased(t *testing.T) {
	lockFile := filepath.Join(t.TempDir(), "instance.lock")
	name := "Acervo-test-" + filepath.Base(t.TempDir())

	first, err := Acquire(name, lockFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(name, lockFile); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("segunda instância deveria falhar, veio %v", err)
	}
	first.Release()
	first.Release() // liberar de novo não faz nada

	again, err := Acquire(name, lockFile)
	if err != nil {
		t.Fatalf("depois de liberar, deveria conseguir: %v", err)
	}
	again.Release()
}

func TestPublishAndRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instance.json")
	if err := Publish(path, Info{PID: 42, URL: "http://127.0.0.1:5000/?s=x"}); err != nil {
		t.Fatal(err)
	}
	info, err := Read(path)
	if err != nil || info.PID != 42 || info.URL != "http://127.0.0.1:5000/?s=x" {
		t.Fatalf("Read = %+v, %v", info, err)
	}
	// O endereço leva o segredo da sessão: só o dono lê. O Windows não usa
	// esses bits (lá quem protege é a permissão da pasta do usuário).
	if stat, _ := os.Stat(path); runtime.GOOS != "windows" && stat.Mode().Perm() != 0o600 {
		t.Fatalf("permissão = %v, queria 0600", stat.Mode().Perm())
	}
}
