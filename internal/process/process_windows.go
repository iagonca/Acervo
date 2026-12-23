//go:build windows

package process

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// createNoWindow impede que cada chamada abra uma janela de
// console piscando na tela.
const createNoWindow = 0x08000000

// configurePlatform esconde a janela e prepara o Job Object.
//
// No Windows, matar um processo não mata os filhos dele: o ffmpeg
// que o yt-dlp abriu continuaria gravando depois de a pessoa cancelar. Um
// Job Object com KILL_ON_JOB_CLOSE resolve: todos os processos dentro dele
// morrem quando o Job é encerrado ou fechado.
func configurePlatform(command *exec.Cmd) platformState {
	command.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	state := &windowsState{}
	command.Cancel = func() error {
		state.terminate()
		if command.Process != nil {
			return command.Process.Kill()
		}
		return nil
	}
	return state
}

type windowsState struct {
	mu  sync.Mutex
	job windows.Handle
}

func (s *windowsState) started(command *exec.Cmd) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false, uint32(command.Process.Pid))
	if err != nil {
		windows.CloseHandle(job)
		return
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		windows.CloseHandle(job)
		return
	}
	s.mu.Lock()
	s.job = job
	s.mu.Unlock()
}

func (s *windowsState) terminate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != 0 {
		windows.TerminateJobObject(s.job, 1)
	}
}

// finished fecha o Job. Com KILL_ON_JOB_CLOSE, algum filho que tenha ficado
// para trás depois de o programa sair também é encerrado.
func (s *windowsState) finished() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != 0 {
		windows.CloseHandle(s.job)
		s.job = 0
	}
}
