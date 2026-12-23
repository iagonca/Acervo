package homilies

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// cleanStaging apaga os restos de uma execução interrompida.
func cleanStaging(directory string) error {
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			if err := os.Remove(filepath.Join(directory, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// deliver move o arquivo pronto para a pasta das homilias e devolve o nome
// dele. O que já existe lá nunca é sobrescrito, e o nome definitivo só
// aparece com o arquivo completo.
func deliver(source, directory string) (string, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", err
	}
	if info.Size() == 0 {
		return "", errors.New("o arquivo resultante veio vazio")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return "", err
	}
	name := filepath.Base(source)
	final := filepath.Join(directory, name)
	if _, err := os.Lstat(final); err == nil {
		return "", fmt.Errorf("já existe um arquivo chamado %q na pasta das homilias", name)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if os.Rename(source, final) == nil {
		return name, nil
	}
	// Em discos diferentes não dá para renomear, só copiar. O OneDrive não
	// sincroniza arquivos .tmp, então ele não vê a cópia pela metade.
	partial := final + ".tmp"
	err = copyFile(source, partial)
	if err == nil {
		err = os.Rename(partial, final)
	}
	if err != nil {
		os.Remove(partial)
		return "", err
	}
	// O próximo download limpa o que sobrar aqui.
	os.Remove(source)
	return name, nil
}

func copyFile(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.Create(target)
	if err != nil {
		return err
	}
	_, err = io.Copy(output, input)
	return errors.Join(err, output.Sync(), output.Close())
}
