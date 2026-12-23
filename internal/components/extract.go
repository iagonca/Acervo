package components

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// ExtractFiles extrai de um zip só os arquivos com esses nomes, em qualquer
// pasta dele, direto na raiz de destination. Serve para pegar o ffmpeg.exe de
// dentro de "ffmpeg-9.0.2-essentials_build/bin/". Os caminhos do zip nunca são
// usados para gravar, então ele não tem como escrever fora do destino.
func ExtractFiles(zipPath, destination string, names ...string) error {
	archive, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("abrir %s: %w", filepath.Base(zipPath), err)
	}
	defer archive.Close()
	if err := os.MkdirAll(destination, 0o755); err != nil {
		return err
	}
	missing := slices.Clone(names)
	for _, entry := range archive.File {
		index := slices.Index(missing, path.Base(entry.Name))
		if index < 0 || entry.FileInfo().IsDir() {
			continue
		}
		if err := extractFile(entry, filepath.Join(destination, missing[index])); err != nil {
			return err
		}
		missing = slices.Delete(missing, index, index+1)
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s não tem %v", filepath.Base(zipPath), missing)
	}
	return nil
}

// maxExtractedSize limita cada arquivo extraído. O leitor de zip já recusa um
// conteúdo maior que o declarado.
const maxExtractedSize = 500 << 20

func extractFile(entry *zip.File, target string) error {
	if entry.UncompressedSize64 > maxExtractedSize {
		return errTooLarge
	}
	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer source.Close()
	output, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, source)
	return errors.Join(copyErr, output.Close())
}
