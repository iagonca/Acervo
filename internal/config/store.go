package config

import (
	"errors"
	"os"
	"sync"

	"github.com/iagonca/Acervo/internal/atomicfile"
)

// Store dá acesso concorrente à configuração: o agendador, os módulos e a
// interface leem e alteram ao mesmo tempo, de goroutines diferentes. Toda
// alteração é gravada em disco na hora.
type Store struct {
	path string
	mu   sync.Mutex
	cfg  Config
}

// Open carrega a configuração do disco. Um conteúdo ilegível não impede o app
// de abrir: vale o padrão, o original é guardado ao lado para dar para
// investigar, e o erro volta junto. Um arquivo que não deu para ler agora
// devolve só o erro, porque a próxima gravação apagaria o que está lá.
func Open(path string) (*Store, error) {
	cfg, err := Load(path)
	if errors.Is(err, ErrUnreadable) {
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			readErr = atomicfile.Write(path+".corrupt", data, 0o600)
		}
		if readErr != nil {
			return nil, readErr
		}
	} else if err != nil {
		return nil, err
	}
	return &Store{path: path, cfg: cfg}, err
}

// Get devolve uma cópia da configuração atual.
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Update aplica change e grava. Se a gravação falhar, a mudança é desfeita
// em memória também, para o que está na tela não divergir do disco.
func (s *Store) Update(change func(*Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	change(&next)
	if err := Save(s.path, next); err != nil {
		return err
	}
	next.normalize()
	s.cfg = next
	return nil
}
