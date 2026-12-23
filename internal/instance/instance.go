// Package instance garante que só um Acervo rode por usuário.
//
// Duas instâncias disparariam a sincronização duas vezes e brigariam pela
// mesma pasta. Quem abre o app pela segunda vez (atalho do Menu Iniciar,
// duplo clique no .exe) só deve abrir a interface da instância que já está
// rodando; o endereço dela fica em paths.Layout.InstanceFile.
package instance

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/iagonca/Acervo/internal/atomicfile"
)

// ErrAlreadyRunning indica que outra instância tem a trava.
var ErrAlreadyRunning = errors.New("o Acervo já está aberto")

// Lock é a trava da instância. Release a libera.
type Lock struct {
	release func()
}

// Release libera a trava. Chamar mais de uma vez não faz nada.
func (l *Lock) Release() {
	if l != nil && l.release != nil {
		l.release()
		l.release = nil
	}
}

// Acquire tenta pegar a trava. lockFile só é usado fora do Windows.
func Acquire(name, lockFile string) (*Lock, error) {
	return acquire(name, lockFile)
}

// Info é o que a instância em execução publica para as outras.
type Info struct {
	PID int    `json:"pid"`
	URL string `json:"url"`
}

// Publish grava o endereço da interface desta instância. O endereço leva o
// segredo da sessão, por isso o arquivo só pode ser lido pelo próprio usuário.
func Publish(path string, info Info) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}

// Read lê o endereço publicado pela instância em execução.
func Read(path string) (Info, error) {
	var info Info
	data, err := os.ReadFile(path)
	if err != nil {
		return info, err
	}
	return info, json.Unmarshal(data, &info)
}
