package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCreatesFoldersAndLeavesNoTemporary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "b", "config.json")

	if err := Write(path, []byte("conteúdo"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "conteúdo" {
		t.Fatalf("conteúdo lido = %q, erro = %v", data, err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, "a", "b", "*.tmp"))
	if len(leftovers) != 0 {
		t.Fatalf("temporários deixados para trás: %v", leftovers)
	}
}

func TestWriteReplacesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	for _, content := range []string{"primeiro", "segundo"} {
		if err := Write(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	if string(data) != "segundo" {
		t.Fatalf("esperava o segundo conteúdo, veio %q", data)
	}
}

func TestWriteJSONIndents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	if err := WriteJSON(path, map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "{\n  \"a\": 1\n}\n" {
		t.Fatalf("JSON inesperado: %q", data)
	}
}
