// Package atomicfile grava arquivos de forma atômica: escreve ao lado e troca.
//
// O app roda o dia inteiro numa máquina que pode desligar a qualquer momento.
// Sem a troca atômica, uma queda de energia no meio da escrita deixaria um
// JSON truncado, e o app subiria sem configuração.
package atomicfile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Write grava data em path, criando as pastas que faltarem.
func Write(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	// Se algo falhar antes da troca, o temporário não fica para trás.
	defer os.Remove(temporaryName)

	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Chmod(temporaryName, perm); err != nil {
		return err
	}
	return os.Rename(temporaryName, path)
}

// WriteJSON serializa value com indentação e grava de forma atômica.
func WriteJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("serializar %s: %w", filepath.Base(path), err)
	}
	return Write(path, append(data, '\n'), 0o644)
}
