package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadMissingFileReturnsDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Schedule.Time != "07:00" || !cfg.Schedule.Enabled || cfg.Downloader.Concurrency != 2 {
		t.Fatalf("padrões inesperados: %+v", cfg)
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	original := Default()
	original.Schedule.Time = "06:30"
	original.LastScheduledRun = time.Date(2026, 9, 29, 6, 30, 0, 0, time.UTC)

	if err := Save(path, original); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Schedule.Time != "06:30" || !loaded.LastScheduledRun.Equal(original.LastScheduledRun) {
		t.Fatalf("ida e volta perdeu dados: %+v", loaded)
	}
}

func TestLoadNormalizesOutOfRangeValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(path, []byte(`{"downloader": {"concurrency": 40}, "schedule": {"time": ""}}`), 0o644)

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Downloader.Concurrency != 5 || cfg.Schedule.Time != "07:00" {
		t.Fatalf("normalização falhou: %+v", cfg)
	}
}

func TestLoadCorruptedFileReportsAndReturnsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	os.WriteFile(path, []byte("{isso não é json"), 0o644)

	cfg, err := Load(path)
	if err == nil {
		t.Fatal("esperava erro para arquivo ilegível")
	}
	if cfg.Schedule.Time != "07:00" {
		t.Fatalf("esperava os padrões junto com o erro, veio %+v", cfg)
	}
}
