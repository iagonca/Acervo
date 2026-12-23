package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/homilies"
	"github.com/iagonca/Acervo/internal/paths"
)

// pythonInstall monta o que a versão em Python deixa no disco.
func pythonInstall(t *testing.T) (layout paths.Layout, dataDir string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("LOCALAPPDATA", root)
	dataDir, err := homilies.DefaultDataDir()
	if err != nil {
		t.Fatal(err)
	}
	layout = paths.Layout{Root: filepath.Join(root, "Acervo")}
	folder := filepath.Join(root, "Homilias")
	for path, content := range map[string]string{
		layout.ConfigFile(): `{"schedule": {"enabled": true, "time": "06:30"}, "downloader": {"concurrency": 3},
			"components": {"homilies": "2.0.0", "python": "3.14.7"}, "setup_completed": true}`,
		// A versão 1.x gravava as chaves em português.
		layout.HomiliesConfig():                            `{"pasta_destino": "` + filepath.ToSlash(folder) + `"}`,
		filepath.Join(dataDir, "estado.json"):              `{"baixados": {"a": {"numero": "0001", "titulo": "A", "arquivo": "0001 - A.mp4"}}, "ignorados": {"b": "B"}}`,
		filepath.Join(folder, "0001 - A.mp4"):              "video",
		layout.DownloaderHistory():                         `[{"id": "1", "state": "done"}]`,
		layout.DownloaderPresets():                         `[{"name": "Aulas", "preset": "video"}]`,
		layout.DownloaderArchive():                         "youtube a\n",
		filepath.Join(layout.Root, "github-token.bin"):     "segredo",
		filepath.Join(layout.Root, "python", "python.exe"): "x",
	} {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return layout, dataDir
}

func open(t *testing.T, layout paths.Layout) *desktopApp {
	t.Helper()
	if err := backup(layout); err != nil {
		t.Fatal(err)
	}
	a, err := build(layout, Options{Version: "0.2.0"}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.cancel(); a.server.Close() })
	return a
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestOpensTheDataOfThePythonVersion(t *testing.T) {
	layout, _ := pythonInstall(t)
	a := open(t, layout)
	a.homilies.RefreshStatus()
	a.removeObsolete()

	status := a.homilies.Snapshot().Status
	if status == nil || status.KnownIDs != 1 || status.Ignored != 1 || status.NeedsAnchor || status.NextNumber != "0002" {
		t.Fatalf("homilias = %+v (%s)", status, a.homilies.Snapshot().StatusError)
	}
	if cfg := a.config.Get(); cfg.Schedule.Time != "06:30" || cfg.Downloader.Concurrency != 3 || !cfg.SetupCompleted {
		t.Fatalf("config = %+v", cfg)
	}
	if len(a.downloader.Jobs()) != 1 || len(a.downloader.Presets()) != 1 {
		t.Fatal("o histórico ou as predefinições se perderam")
	}
	if a.dataProblem() != "" || exists(filepath.Join(layout.Root, "python")) || exists(filepath.Join(layout.Root, "github-token.bin")) {
		t.Fatalf("sobrou algo da versão anterior: %q", a.dataProblem())
	}
	// A leitura traduziu o config.json das homilias; a cópia é a original.
	data, err := os.ReadFile(filepath.Join(layout.BackupDir(), "homilies-config.json"))
	if err != nil || !strings.Contains(string(data), "pasta_destino") {
		t.Fatalf("cópia = %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(layout.BackupDir()); len(entries) != 6 {
		t.Fatalf("cópias: %v", entries)
	}
}

func TestUnreadableDataDeletesNothingAndIsExplained(t *testing.T) {
	for _, name := range []string{"config", "homilies", "state", "history", "presets"} {
		t.Run(name, func(t *testing.T) {
			layout, dataDir := pythonInstall(t)
			path := map[string]string{"config": layout.ConfigFile(), "homilies": layout.HomiliesConfig(),
				"state": filepath.Join(dataDir, "estado.json"), "history": layout.DownloaderHistory(),
				"presets": layout.DownloaderPresets()}[name]
			os.WriteFile(path, []byte("{pela metade"), 0o644)
			a := open(t, layout)
			a.homilies.RefreshStatus()
			a.removeObsolete()
			if !strings.Contains(a.dataProblem(), filepath.Base(path)) {
				t.Fatalf("aviso = %q", a.dataProblem())
			}
			if !exists(filepath.Join(layout.Root, "python", "python.exe")) || !exists(filepath.Join(layout.Root, "github-token.bin")) {
				t.Fatal("apagou arquivos da versão anterior sem ter lido tudo")
			}
		})
	}
}

func TestFreshInstallOpensWithoutWarnings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("LOCALAPPDATA", root)
	a := open(t, paths.Layout{Root: filepath.Join(root, "Acervo")})
	if a.dataProblem() != "" || a.config.Get().SetupCompleted {
		t.Fatalf("aviso = %q", a.dataProblem())
	}
}
