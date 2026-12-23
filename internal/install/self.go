package install

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// NeedsSelfInstall diz se o executável em uso não é o instalado, como quando
// a pessoa abre o Acervo.exe direto da pasta Downloads.
func NeedsSelfInstall(running, installed string) bool {
	return !samePath(running, installed)
}

func samePath(a, b string) bool {
	cleanA, errA := filepath.Abs(a)
	cleanB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return a == b
	}
	if resolved, err := filepath.EvalSymlinks(cleanA); err == nil {
		cleanA = resolved
	}
	if resolved, err := filepath.EvalSymlinks(cleanB); err == nil {
		cleanB = resolved
	}
	// O sistema de arquivos do Windows não diferencia maiúsculas.
	return strings.EqualFold(cleanA, cleanB)
}

// CopySelf copia o executável em uso para o lugar da instalação.
func CopySelf(running, installed string) error {
	if err := os.MkdirAll(filepath.Dir(installed), 0o755); err != nil {
		return err
	}
	source, err := os.Open(running)
	if err != nil {
		return err
	}
	defer source.Close()

	temporary := installed + ".copying"
	target, err := os.OpenFile(temporary, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		os.Remove(temporary)
		return err
	}
	if err := target.Close(); err != nil {
		os.Remove(temporary)
		return err
	}
	return os.Rename(temporary, installed)
}
