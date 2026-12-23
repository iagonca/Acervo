package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/components"
	"github.com/iagonca/Acervo/internal/install"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/ui"
)

type fakeTools struct {
	mu      sync.Mutex
	calls   []string
	failing string
}

func (f *fakeTools) do(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	if name == f.failing {
		return errors.New("sem internet")
	}
	return nil
}

func (f *fakeTools) InstallTool(_ context.Context, tool install.Tool, _ components.ProgressFunc) error {
	return f.do(tool.Name)
}
func (f *fakeTools) YtDlpVersion() string { return "" }
func (f *fakeTools) InstallYtDlp(_ context.Context, progress components.ProgressFunc) error {
	progress(5, 10)
	return f.do("ytdlp")
}

func newInstaller(t *testing.T, tools *fakeTools) *Installer {
	t.Helper()
	return &Installer{Layout: paths.Layout{Root: t.TempDir()}, Components: tools, GOOS: "windows"}
}

func waitFinished(t *testing.T, installer *Installer) ui.SetupSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if snapshot := installer.Snapshot(); snapshot.Finished {
			return snapshot
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a instalação não terminou")
	return ui.SetupSnapshot{}
}

func states(snapshot ui.SetupSnapshot) map[string]string {
	result := map[string]string{}
	for _, step := range snapshot.Steps {
		result[step.Key] = step.State
	}
	return result
}

func TestInstallRunsEveryMissingStep(t *testing.T) {
	tools := &fakeTools{}
	installer := newInstaller(t, tools)
	finished := make(chan struct{})
	installer.Finished = func() { close(finished) }

	if err := installer.StartInstall(); err != nil {
		t.Fatal(err)
	}
	snapshot := waitFinished(t, installer)
	<-finished
	for key, state := range states(snapshot) {
		if state != "done" {
			t.Errorf("%s = %s", key, state)
		}
	}
	if len(tools.calls) != 3 {
		t.Fatalf("chamadas = %v", tools.calls)
	}
}

func TestInstallSkipsWhatIsAlreadyThere(t *testing.T) {
	tools := &fakeTools{}
	installer := newInstaller(t, tools)
	ffmpeg := filepath.Join(installer.Layout.ToolsDir(), "ffmpeg", install.FFmpeg.Version)
	os.MkdirAll(ffmpeg, 0o755)
	os.WriteFile(filepath.Join(ffmpeg, "ffmpeg.exe"), nil, 0o644)
	os.WriteFile(filepath.Join(ffmpeg, "ffprobe.exe"), nil, 0o644)

	if got := states(installer.Snapshot())["ffmpeg"]; got != "skipped" {
		t.Fatalf("antes de instalar, ffmpeg = %s", got)
	}
	installer.StartInstall()
	snapshot := waitFinished(t, installer)
	if states(snapshot)["ffmpeg"] != "skipped" {
		t.Fatal("ffmpeg já instalado não deveria ser baixado de novo")
	}
	for _, call := range tools.calls {
		if call == "ffmpeg" {
			t.Fatal("ffmpeg baixado de novo")
		}
	}
}

func TestInstallStopsAtTheFirstFailure(t *testing.T) {
	tools := &fakeTools{failing: "deno"}
	installer := newInstaller(t, tools)
	installer.StartInstall()
	snapshot := waitFinished(t, installer)
	got := states(snapshot)
	if got["ytdlp"] != "done" || got["deno"] != "failed" || got["ffmpeg"] != "pending" {
		t.Fatalf("estados = %v", got)
	}
	if !snapshot.Failed() || snapshot.Steps[1].Error != "sem internet" {
		t.Fatalf("falha não registrada: %+v", snapshot.Steps[1])
	}
}

func TestOutsideWindowsNothingIsDownloaded(t *testing.T) {
	tools := &fakeTools{}
	installer := newInstaller(t, tools)
	installer.GOOS = "darwin"
	installer.StartInstall()
	waitFinished(t, installer)
	if len(tools.calls) != 0 {
		t.Fatalf("em desenvolvimento nada deveria ser baixado: %v", tools.calls)
	}
}

func TestProgressUpdatesTheStep(t *testing.T) {
	installer := newInstaller(t, &fakeTools{})
	installer.StartInstall()
	step := waitFinished(t, installer).Steps[0]
	if step.Done != 5 || step.Total != 10 || step.Percent() != 50 {
		t.Fatalf("progresso = %+v", step)
	}
}

func TestMigrateImportsConfig(t *testing.T) {
	installer := newInstaller(t, &fakeTools{})
	legacyDir := t.TempDir()
	os.WriteFile(filepath.Join(legacyDir, "config.json"), []byte(`{"playlist_url": "x"}`), 0o644)
	removed := false
	installer.RemoveLegacyTask = func(context.Context) error { removed = true; return nil }

	result, err := installer.Migrate(context.Background(), install.Legacy{ProjectDir: legacyDir}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !result.ConfigImported || !result.TaskRemoved || !removed {
		t.Fatalf("resultado = %+v", result)
	}
	if _, err := os.Stat(installer.Layout.HomiliesConfig()); err != nil {
		t.Fatal("arquivos não copiados")
	}
}
