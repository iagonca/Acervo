package install

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/iagonca/Acervo/internal/components"
)

// Tool é um programa de terceiros com versão e conteúdo fixos no código. Ele só
// muda junto com uma versão do app. Cada versão fica em <raiz>\<Name>\<Version>,
// e por isso trocar de versão não mexe na que estiver rodando.
type Tool struct {
	Name    string
	Version string
	URL     string
	SHA256  string
	Files   []string
}

// Deno roda o JavaScript do YouTube para o yt-dlp.
var Deno = Tool{
	Name:    "deno",
	Version: "2.9.9",
	URL:     "https://github.com/denoland/deno/releases/download/v2.9.9/deno-x86_64-pc-windows-msvc.zip",
	SHA256:  "efdeb5d780faba02b4af2dddaaae6b360c188f97f0e43774df56e0240b7aeade",
	Files:   []string{"deno.exe"},
}

// FFmpeg junta áudio e vídeo. Vem das builds "essentials" do gyan.dev, no
// espelho do GitHub, que guarda as versões antigas.
var FFmpeg = Tool{
	Name:    "ffmpeg",
	Version: "9.1",
	URL:     "https://github.com/GyanD/codexffmpeg/releases/download/9.1/ffmpeg-9.1-essentials_build.zip",
	SHA256:  "b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd",
	Files:   []string{"ffmpeg.exe", "ffprobe.exe"},
}

func (t Tool) dir(root string) string { return filepath.Join(root, t.Name, t.Version) }

// Installed diz se a versão fixada está no lugar.
func (t Tool) Installed(root string) bool { return hasFiles(t.dir(root), t.Files...) }

// Locate devolve a pasta com os arquivos da ferramenta, ou vazio. Enquanto a
// versão fixada não chega, vale a anterior, inclusive a que as primeiras
// versões do app deixavam direto em <raiz>\<Name>.
func (t Tool) Locate(root string) string {
	others, _ := filepath.Glob(filepath.Join(root, t.Name, "[0-9]*"))
	for _, dir := range append([]string{t.dir(root)}, append(others, filepath.Join(root, t.Name))...) {
		if hasFiles(dir, t.Files...) {
			return dir
		}
	}
	return ""
}

// Install baixa e confere a versão fixada.
func (t Tool) Install(ctx context.Context, client *http.Client, root string, progress components.ProgressFunc) error {
	staging := filepath.Join(root, t.Name, "installing")
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	archive, extracted := filepath.Join(staging, t.Name+".zip"), filepath.Join(staging, "files")
	if err := components.DownloadVerified(ctx, client, t.URL, t.SHA256, archive, progress); err != nil {
		return fmt.Errorf("baixar %s: %w", t.Name, err)
	}
	if err := components.ExtractFiles(archive, extracted, t.Files...); err != nil {
		return err
	}
	return renameWhenFree(extracted, t.dir(root))
}

// RemoveOthers apaga o que não for da versão fixada. O que estiver em uso fica
// para a próxima vez.
func (t Tool) RemoveOthers(root string) {
	entries, _ := os.ReadDir(filepath.Join(root, t.Name))
	for _, entry := range entries {
		if entry.Name() != t.Version {
			_ = os.RemoveAll(filepath.Join(root, t.Name, entry.Name()))
		}
	}
}

func hasFiles(dir string, files ...string) bool {
	for _, file := range files {
		if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
			return false
		}
	}
	return true
}
