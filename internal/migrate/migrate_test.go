package migrate

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/iagonca/Acervo/internal/paths"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var result []string
	for _, entry := range entries {
		result = append(result, entry.Name())
	}
	return result
}

func TestBackupKeepsTheFirstCopy(t *testing.T) {
	root := t.TempDir()
	app, homilies := filepath.Join(root, "Acervo", "config.json"), filepath.Join(root, "Acervo", "homilies", "config.json")
	write(t, app, "original")
	write(t, homilies, "das homilias")
	files := []string{app, homilies, filepath.Join(root, "ausente.json")}
	dir := filepath.Join(root, "backup")

	if err := Backup(dir, files); err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); !slices.Equal(got, []string{"Acervo-config.json", "homilies-config.json"}) {
		t.Fatalf("cópia = %v", got)
	}
	write(t, app, "alterado")
	if err := Backup(dir, files); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "Acervo-config.json")); string(data) != "original" {
		t.Fatalf("a segunda abertura trocou a cópia: %q", data)
	}
}

func TestInterruptedBackupStartsOver(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "backup")
	write(t, filepath.Join(dir+".partial", "resto.json"), "pela metade")
	// Uma pasta no lugar do arquivo é algo que existe e não dá para ler.
	unreadable := filepath.Join(root, "Acervo", "config.json")
	os.MkdirAll(unreadable, 0o755)

	if err := Backup(dir, []string{unreadable}); err == nil {
		t.Fatal("a cópia que falhou passou por feita")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("a cópia incompleta ficou no lugar da boa")
	}
	os.Remove(unreadable)
	write(t, unreadable, "bom")
	if err := Backup(dir, []string{unreadable}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); !slices.Equal(got, []string{"Acervo-config.json"}) {
		t.Fatalf("cópia = %v", got)
	}
}

func TestRemoveObsoleteKeepsTheData(t *testing.T) {
	layout := paths.Layout{Root: t.TempDir()}
	obsolete := []string{"github-token.bin", "python/python.exe", "python/Lib/site-packages/x.py",
		"services/downloader/versions/0.1.0/run.py", "services/downloader/current.txt",
		"services/homilies/versions/2.0.0/run.py", "services/homilies/current.txt", "services/homilies/previous.txt"}
	kept := []string{"Acervo.exe", "config.json", "services/homilies/config.json", "downloader/history.json",
		"downloader/archive.txt", "tools/ffmpeg/ffmpeg.exe", "backup/Acervo-config.json"}
	for _, name := range append(slices.Clone(obsolete), kept...) {
		write(t, filepath.Join(layout.Root, filepath.FromSlash(name)), "x")
	}
	// A segunda vez, já sem nada para apagar, também não é erro.
	for range 2 {
		if err := RemoveObsolete(layout); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range obsolete {
		if _, err := os.Stat(filepath.Join(layout.Root, name)); err == nil {
			t.Errorf("%s não foi apagado", name)
		}
	}
	for _, name := range kept {
		if _, err := os.Stat(filepath.Join(layout.Root, name)); err != nil {
			t.Errorf("%s foi apagado", name)
		}
	}
	if got := names(t, filepath.Join(layout.Root, "services")); !slices.Equal(got, []string{"homilies"}) {
		t.Fatalf("services = %v", got)
	}
}
