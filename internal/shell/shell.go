// Package shell abre coisas com o programa padrão do sistema: o navegador
// para a interface, o Explorer para uma pasta, o player para um vídeo.
package shell

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
)

// OpenURL abre um endereço no navegador padrão.
func OpenURL(url string) error {
	switch runtime.GOOS {
	case "windows":
		// rundll32 abre no navegador padrão sem passar pelo cmd, que
		// interpretaria o "&" da URL.
		return start("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		return start("open", url)
	default:
		return start("xdg-open", url)
	}
}

// OpenPath abre uma pasta no gerenciador de arquivos, ou um arquivo no
// programa associado a ele.
func OpenPath(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "windows":
		return start("explorer", path)
	case "darwin":
		return start("open", path)
	default:
		return start("xdg-open", path)
	}
}

// Reveal abre a pasta de um arquivo com ele selecionado.
func Reveal(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "windows":
		return start("explorer", "/select,"+path)
	case "darwin":
		return start("open", "-R", path)
	default:
		return errors.New("mostrar na pasta não é suportado neste sistema")
	}
}

// start abre o programa sem esperar ele fechar.
func start(name string, args ...string) error {
	command := exec.Command(name, args...)
	if err := command.Start(); err != nil {
		return err
	}
	go command.Wait()
	return nil
}

// notifyLimit cabe com folga no balão do Windows, que corta em 255.
const notifyLimit = 200

// Notify mostra um aviso perto do relógio e volta quando ele some. Fora do
// Windows não faz nada.
func Notify(title, message string) error {
	if runes := []rune(message); len(runes) > notifyLimit {
		message = string(runes[:notifyLimit-1]) + "…"
	}
	return notify(title, message)
}
