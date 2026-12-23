package update

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/iagonca/Acervo/internal/atomicfile"
	"github.com/iagonca/Acervo/internal/components"
	"github.com/iagonca/Acervo/internal/signing"
)

// SelfUpdate troca o executável do app pela versão nova.
//
// O Windows não deixa sobrescrever um executável em uso, mas deixa
// renomeá-lo. A troca é: atual → .old, novo → nome original. O processo
// antigo abre o novo e espera um sinal (um arquivo) de que ele subiu. Se o
// sinal não vier a tempo, o antigo desfaz a troca e continua rodando. Assim
// uma versão quebrada nunca deixa o PC sem o app.
type SelfUpdate struct {
	// ExePath é o caminho do executável em uso.
	ExePath string
	// Version é a versão dele.
	Version string
	// Key confere a assinatura da versão nova.
	Key ed25519.PublicKey
}

// pending descreve o .new. Fica gravado ao lado dele, para a atualização
// sobreviver a um reinício do PC entre o download e a troca.
type pending struct {
	Version   string `json:"version"`
	Signature string `json:"signature"`
}

func (s SelfUpdate) oldPath() string    { return s.ExePath + ".old" }
func (s SelfUpdate) newPath() string    { return s.ExePath + ".new" }
func (s SelfUpdate) markerPath() string { return s.ExePath + ".healthy" }

func (s SelfUpdate) pendingPath() string { return s.newPath() + ".json" }

// accept confere o .new recém-baixado e o deixa à espera da troca.
func (s SelfUpdate) accept(version, signature string) error {
	if err := atomicfile.WriteJSON(s.pendingPath(), pending{version, signature}); err != nil {
		return err
	}
	return s.verify()
}

func (s SelfUpdate) readPending() (pending, error) {
	var next pending
	data, err := os.ReadFile(s.pendingPath())
	if err == nil {
		err = json.Unmarshal(data, &next)
	}
	return next, err
}

// verify confere se o .new é mais novo que a versão atual e foi assinado pela
// chave do app. Se não for, apaga o arquivo.
func (s SelfUpdate) verify() error {
	next, err := s.readPending()
	if err == nil {
		err = s.check(next)
	}
	if err != nil {
		removeQuietly(s.newPath())
		removeQuietly(s.pendingPath())
		return fmt.Errorf("versão nova recusada: %w", err)
	}
	return nil
}

func (s SelfUpdate) check(next pending) error {
	if !s.isNewer(next.Version) {
		return fmt.Errorf("a %s não é mais nova que a %s", next.Version, s.Version)
	}
	hash, err := components.SHA256File(s.newPath())
	if err != nil {
		return err
	}
	return signing.Verify(s.Key, next.Version, hash, next.Signature)
}

func (s SelfUpdate) isNewer(version string) bool {
	next, err := ParseVersion(version)
	if err != nil {
		return false
	}
	current, err := ParseVersion(s.Version)
	return err == nil && next.Newer(current)
}

// Pending devolve a versão do .new à espera da troca, ou "" se não houver.
func (s SelfUpdate) Pending() string {
	next, err := s.readPending()
	if _, statErr := os.Stat(s.newPath()); err != nil || statErr != nil || !s.isNewer(next.Version) {
		return ""
	}
	return next.Version
}

// Swap põe o arquivo .new no lugar do executável, guardando o atual em .old.
func (s SelfUpdate) Swap() error {
	// O arquivo pode ter ficado dias no disco desde que foi conferido.
	if err := s.verify(); err != nil {
		return err
	}
	removeQuietly(s.oldPath())
	removeQuietly(s.markerPath())
	removeQuietly(s.pendingPath())
	if err := os.Rename(s.ExePath, s.oldPath()); err != nil {
		return fmt.Errorf("guardar a versão atual: %w", err)
	}
	if err := os.Rename(s.newPath(), s.ExePath); err != nil {
		// Sem a versão nova no lugar, volta a atual imediatamente.
		_ = os.Rename(s.oldPath(), s.ExePath)
		return fmt.Errorf("instalar a versão nova: %w", err)
	}
	return nil
}

// Revert desfaz o Swap: a versão guardada em .old volta ao lugar.
func (s SelfUpdate) Revert() error {
	if _, err := os.Stat(s.oldPath()); err != nil {
		return errors.New("não há versão anterior guardada")
	}
	removeQuietly(s.ExePath)
	return os.Rename(s.oldPath(), s.ExePath)
}

// MarkHealthy é chamado pela versão nova quando ela sobe bem.
func (s SelfUpdate) MarkHealthy() error {
	return os.WriteFile(s.markerPath(), []byte(time.Now().Format(time.RFC3339)), 0o644)
}

// WaitHealthy espera o sinal da versão nova, conferindo a cada intervalo.
func (s SelfUpdate) WaitHealthy(ctx context.Context, timeout, interval time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(s.markerPath()); err == nil {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
}

// Cleanup apaga os restos de uma atualização concluída. A versão nova chama
// ao subir, depois de marcar que está bem.
func (s SelfUpdate) Cleanup() {
	removeQuietly(s.oldPath())
	removeQuietly(s.newPath())
	removeQuietly(s.pendingPath())
}

func removeQuietly(path string) { _ = os.RemoveAll(path) }
