package config

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStoreUpdateIsSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(c *Config) { c.Schedule.Time = "06:30" }); err != nil {
		t.Fatal(err)
	}
	reopened, _ := Open(path)
	if reopened.Get().Schedule.Time != "06:30" {
		t.Fatal("a alteração não foi gravada em disco")
	}
}

func TestUnreadableConfigOpensWithDefaultsAndKeepsTheOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(path, []byte("{pela metade"), 0o644)
	store, err := Open(path)
	if store == nil || !errors.Is(err, ErrUnreadable) || store.Get().Schedule.Time != "07:00" {
		t.Fatalf("Open = %v, %v", store, err)
	}
	store.Update(func(c *Config) {})
	if data, _ := os.ReadFile(path + ".corrupt"); string(data) != "{pela metade" {
		t.Fatalf("o original se perdeu: %q", data)
	}
}

func TestConfigThatCannotBeReadNowIsNotReplaced(t *testing.T) {
	// Uma pasta no lugar do arquivo existe e não dá para ler.
	if store, err := Open(t.TempDir()); store != nil || err == nil {
		t.Fatalf("abriu com o padrão, e a próxima gravação apagaria o original: %v, %v", store, err)
	}
}

func TestStoreFailedSaveKeepsPreviousValue(t *testing.T) {
	dir := t.TempDir()
	store, _ := Open(filepath.Join(dir, "sub", FileName))
	// Um arquivo no lugar da pasta faz a gravação falhar.
	os.WriteFile(filepath.Join(dir, "sub"), []byte("x"), 0o644)

	if err := store.Update(func(c *Config) { c.Schedule.Time = "05:00" }); err == nil {
		t.Fatal("esperava falha ao gravar")
	}
	if store.Get().Schedule.Time != "07:00" {
		t.Fatal("a mudança ficou em memória mesmo sem ser gravada")
	}
}

func TestStoreConcurrentUpdates(t *testing.T) {
	store, _ := Open(filepath.Join(t.TempDir(), FileName))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			store.Update(func(c *Config) { c.Downloader.Concurrency = c.Downloader.Concurrency%5 + 1 })
			store.Get()
		}()
	}
	wg.Wait()
}
