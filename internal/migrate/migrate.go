// Package migrate cuida dos dados de quem usava a versão que rodava em Python.
//
// Os arquivos ficam no mesmo lugar e são lidos como estão. Aqui só se guarda
// uma cópia deles antes da primeira gravação e se apaga, depois que tudo foi
// lido, o que a versão nova não usa mais.
package migrate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/iagonca/Acervo/internal/atomicfile"
	"github.com/iagonca/Acervo/internal/paths"
)

// Backup copia files para dir, uma única vez: com dir já existindo, não faz
// nada. Os nomes levam a pasta de origem, porque há dois config.json.
func Backup(dir string, files []string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	// Uma cópia interrompida no meio não pode passar por completa.
	partial := dir + ".partial"
	if err := os.RemoveAll(partial); err != nil {
		return err
	}
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return err
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("copiar %s: %w", filepath.Base(file), err)
		}
		name := filepath.Base(filepath.Dir(file)) + "-" + filepath.Base(file)
		if err := atomicfile.Write(filepath.Join(partial, name), data, 0o600); err != nil {
			return err
		}
	}
	return os.Rename(partial, dir)
}

// RemoveObsolete apaga o Python embutido, os serviços e o token do GitHub que a
// versão antiga deixou. O config.json das homilias, que mora na pasta de um dos
// serviços, fica.
func RemoveObsolete(layout paths.Layout) error {
	var failures []error
	for _, path := range []string{
		"github-token.bin",
		"python",
		filepath.Join("services", "downloader"),
		filepath.Join("services", "homilies", "versions"),
		filepath.Join("services", "homilies", "current.txt"),
		filepath.Join("services", "homilies", "previous.txt"),
	} {
		failures = append(failures, os.RemoveAll(filepath.Join(layout.Root, path)))
	}
	return errors.Join(failures...)
}
