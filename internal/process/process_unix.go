//go:build !windows

package process

import (
	"os/exec"
	"syscall"
)

// configurePlatform põe o serviço num grupo de processos próprio, para que o
// cancelamento encerre também os filhos (ffmpeg, Deno). Fora do Windows isso
// só é usado em desenvolvimento.
func configurePlatform(command *exec.Cmd) platformState {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		if command.Process == nil {
			return nil
		}
		// PID negativo: o sinal vai para o grupo inteiro.
		return syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	}
	return unixState{}
}

type unixState struct{}

func (unixState) started(*exec.Cmd) {}
func (unixState) finished()         {}
