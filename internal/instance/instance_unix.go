//go:build !windows

package instance

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Fora do Windows a trava é um flock num arquivo; o sistema a libera se o
// processo morrer.
func acquire(_, lockFile string) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(lockFile), 0o755); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(lockFile, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrAlreadyRunning
		}
		return nil, err
	}
	return &Lock{release: func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}}, nil
}
