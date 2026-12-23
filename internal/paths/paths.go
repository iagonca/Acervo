// Package paths define onde cada coisa do app fica no disco.
//
// No Windows tudo mora em %LOCALAPPDATA%\Acervo, fora do OneDrive e sem
// exigir administrador:
//
//	Acervo.exe                 o próprio app (e .new/.old durante atualização)
//	config.json                 preferências e estado do app
//	tools\ytdlp\<versão>\       yt-dlp (ver install.YtDlp)
//	tools\deno\<versão>\, tools\ffmpeg\<versão>\  (ver install.Tool)
//	services\homilies\config.json
//	backup\                     cópia dos dados que a versão em Python deixou
//	downloader\                 histórico, predefinições, registro e parciais
//	logs\desktop.log
//
// Em desenvolvimento (Mac), ACERVO_HOME troca a raiz.
package paths

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

const (
	appName = "Acervo"
	// HomeVariable troca a pasta raiz do app (desenvolvimento e testes).
	HomeVariable = "ACERVO_HOME"
)

// Layout é a árvore de pastas do app a partir de Root.
type Layout struct {
	Root string
}

// Default devolve o layout padrão do sistema.
func Default() (Layout, error) {
	if home := os.Getenv(HomeVariable); home != "" {
		return Layout{Root: home}, nil
	}
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return Layout{}, errors.New("LOCALAPPDATA não definida")
		}
		return Layout{Root: filepath.Join(base, appName)}, nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return Layout{}, err
		}
		return Layout{Root: filepath.Join(home, "Library", "Application Support", appName)}, nil
	default:
		base, err := os.UserConfigDir()
		if err != nil {
			return Layout{}, err
		}
		return Layout{Root: filepath.Join(base, "acervo")}, nil
	}
}

func (l Layout) join(parts ...string) string {
	return filepath.Join(append([]string{l.Root}, parts...)...)
}

// Executable é onde o app instalado fica.
func (l Layout) Executable() string {
	if runtime.GOOS == "windows" {
		return l.join("Acervo.exe")
	}
	return l.join("acervo")
}

func (l Layout) ConfigFile() string { return l.join("config.json") }
func (l Layout) LogFile() string    { return l.join("logs", "desktop.log") }
func (l Layout) BackupDir() string  { return l.join("backup") }

// InstanceFile guarda o endereço da interface da instância em execução, para
// que uma segunda execução do app só abra o navegador nela.
func (l Layout) InstanceFile() string { return l.join("instance.json") }

// ToolsDir guarda o yt-dlp, o Deno e o ffmpeg.
func (l Layout) ToolsDir() string { return l.join("tools") }
func (l Layout) YtDlpDir() string { return l.join("tools", "ytdlp") }

// HomiliesConfig é o config.json das homilias, no lugar em que as instalações
// existentes já o têm.
func (l Layout) HomiliesConfig() string { return l.join("services", "homilies", "config.json") }

func (l Layout) DownloaderHistory() string { return l.join("downloader", "history.json") }
func (l Layout) DownloaderPresets() string { return l.join("downloader", "presets.json") }
func (l Layout) DownloaderArchive() string { return l.join("downloader", "archive.txt") }
func (l Layout) DownloaderPartial() string { return l.join("downloader", "partial") }
