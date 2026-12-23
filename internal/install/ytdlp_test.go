package install

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/iagonca/Acervo/internal/update"
	"github.com/iagonca/Acervo/internal/update/updatetest"
)

const ytdlpRepository = "yt-dlp/yt-dlp"

// verifyFake aceita a "assinatura" feita por publish.
func verifyFake(data, signature []byte) error {
	if string(signature) != "assinado:"+string(data) {
		return errBadSignature
	}
	return nil
}

// newTestYtDlp usa um executável falso cujo conteúdo é a versão que ele informa.
func newTestYtDlp(t *testing.T) (YtDlp, *updatetest.Server) {
	server := updatetest.New(t)
	client := update.NewClient("yt-dlp", "yt-dlp")
	client.BaseURL, client.HTTP = server.URL, server.Client()
	return YtDlp{Dir: filepath.Join(t.TempDir(), "ytdlp"), Releases: client, Verify: verifyFake,
		Check: func(_ context.Context, program string) (string, error) {
			data, err := os.ReadFile(program)
			if string(data) == "quebrado" {
				return "", errors.New("não rodou")
			}
			return string(data), err
		}}, server
}

func publish(server *updatetest.Server, tag, content string) {
	publishAt(server, tag, content, time.Now().AddDate(0, -1, 0))
}

func publishAt(server *updatetest.Server, tag, content string, when time.Time) {
	sums := string(updatetest.Checksum("yt-dlp", []byte("outro"))) + string(updatetest.Checksum("yt-dlp.exe", []byte(content)))
	server.PublishAt(ytdlpRepository, tag, when, map[string][]byte{
		"yt-dlp.exe": []byte(content), "SHA2-256SUMS": []byte(sums), "SHA2-256SUMS.sig": []byte("assinado:" + sums)})
}

func installLatest(y YtDlp) error {
	release, err := y.Latest(context.Background(), 0)
	if err != nil {
		return err
	}
	return y.Install(context.Background(), release, nil)
}

func entries(dir string) []string {
	var names []string
	list, _ := os.ReadDir(dir)
	for _, entry := range list {
		names = append(names, entry.Name())
	}
	return names
}

func TestYtDlpKeepsTheCurrentAndThePreviousVersion(t *testing.T) {
	y, server := newTestYtDlp(t)
	if version, program := y.Current(); version != "" || program != "" {
		t.Fatalf("sem nada instalado, veio %q %q", version, program)
	}
	for _, version := range []string{"2026.09.30", "2026.11.02", "2026.12.12"} {
		publish(server, version, version)
		if err := installLatest(y); err != nil {
			t.Fatal(err)
		}
	}
	version, program := y.Current()
	if version != "2026.12.12" || program != filepath.Join(y.Dir, "2026.12.12", "yt-dlp.exe") {
		t.Fatalf("em uso: %q %q", version, program)
	}
	if got := entries(y.Dir); !slices.Equal(got, []string{"2026.11.02", "2026.12.12"}) {
		t.Fatalf("no disco: %v", got)
	}
}

func TestYtDlpThatDoesNotRunIsNotUsed(t *testing.T) {
	y, server := newTestYtDlp(t)
	publish(server, "2026.11.02", "2026.11.02")
	if err := installLatest(y); err != nil {
		t.Fatal(err)
	}
	// Um que não roda e um que diz ser outra versão.
	for _, content := range []string{"quebrado", "2020.01.01"} {
		publish(server, "2026.12.12", content)
		if err := installLatest(y); !errors.Is(err, ErrCheckFailed) {
			t.Fatalf("%s: esperava ErrCheckFailed, veio %v", content, err)
		}
		if version, _ := y.Current(); version != "2026.11.02" || len(entries(y.Dir)) != 1 {
			t.Fatalf("%s: em uso %q, no disco %v", content, version, entries(y.Dir))
		}
	}
}

func TestUnverifiedYtDlpNeverRuns(t *testing.T) {
	sums := string(updatetest.Checksum("yt-dlp.exe", []byte("original")))
	for name, assets := range map[string]map[string][]byte{
		"trocado":        {"yt-dlp.exe": []byte("trocado"), "SHA2-256SUMS": []byte(sums), "SHA2-256SUMS.sig": []byte("assinado:" + sums)},
		"sem assinatura": {"yt-dlp.exe": []byte("original"), "SHA2-256SUMS": []byte(sums)},
		"lista trocada":  {"yt-dlp.exe": []byte("original"), "SHA2-256SUMS": []byte(sums), "SHA2-256SUMS.sig": []byte("assinado:outra")},
	} {
		y, server := newTestYtDlp(t)
		y.Check = func(context.Context, string) (string, error) {
			t.Errorf("%s: rodou um programa que não confere", name)
			return "2026.12.12", nil
		}
		server.Publish(ytdlpRepository, "2026.12.12", assets)
		if err := installLatest(y); err == nil {
			t.Errorf("%s: instalou", name)
		}
	}
}

func TestYtDlpWaitsAfterPublication(t *testing.T) {
	y, server := newTestYtDlp(t)
	publishAt(server, "2026.12.01", "2026.12.01", time.Now().Add(-100*time.Hour))
	publishAt(server, "2026.12.12", "2026.12.12", time.Now().Add(-time.Hour))
	for minAge, want := range map[time.Duration]string{0: "2026.12.12", 72 * time.Hour: "2026.12.01"} {
		if release, err := y.Latest(context.Background(), minAge); err != nil || release.TagName != want {
			t.Errorf("com espera de %v veio %q, %v", minAge, release.TagName, err)
		}
	}
	if _, err := y.Latest(context.Background(), 1000*time.Hour); err == nil {
		t.Error("deveria dizer que não há versão com essa idade")
	}
}

func TestYtDlpVersionIsNeverAPath(t *testing.T) {
	y, server := newTestYtDlp(t)
	for _, tag := range []string{"../../x", `..\..\x`, "2026.12.12/../../x", "2026.12.12\n", "", "v2026.12.12"} {
		publish(server, tag, tag)
		if _, err := y.Latest(context.Background(), 0); err == nil {
			t.Errorf("aceitou a versão %q", tag)
		}
	}
	// Uma pasta incompleta ou com outro nome não conta como versão.
	os.MkdirAll(filepath.Join(y.Dir, "2026.12.12"), 0o755)
	os.MkdirAll(filepath.Join(y.Dir, "installing"), 0o755)
	os.WriteFile(filepath.Join(y.Dir, "installing", "yt-dlp.exe"), nil, 0o755)
	if version, _ := y.Current(); version != "" {
		t.Fatalf("em uso: %q", version)
	}
}
