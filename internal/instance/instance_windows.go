//go:build windows

package instance

import (
	"errors"

	"golang.org/x/sys/windows"
)

// No Windows a trava é um mutex com nome. "Local\" limita ao usuário da
// sessão, e o sistema libera o mutex sozinho se o processo morrer.
func acquire(name, _ string) (*Lock, error) {
	namePointer, err := windows.UTF16PtrFromString(`Local\` + name)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, true, namePointer)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
		return nil, ErrAlreadyRunning
	}
	if err != nil {
		return nil, err
	}
	return &Lock{release: func() {
		windows.ReleaseMutex(handle)
		windows.CloseHandle(handle)
	}}, nil
}
