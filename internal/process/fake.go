package process

import (
	"context"
	"strings"
	"sync"
)

// FakeRunner é um Runner para testes: responde conforme Handler e registra
// as chamadas.
type FakeRunner struct {
	// Handler recebe o comando e devolve o resultado. As linhas de Stdout são
	// entregues uma a uma no Stream.
	Handler func(cmd Command) (Result, error)

	mu    sync.Mutex
	calls []Command
}

// Calls devolve uma cópia das chamadas feitas até agora.
func (f *FakeRunner) Calls() []Command {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Command(nil), f.calls...)
}

func (f *FakeRunner) record(cmd Command) {
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	f.mu.Unlock()
}

func (f *FakeRunner) Run(ctx context.Context, cmd Command) (Result, error) {
	f.record(cmd)
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return f.Handler(cmd)
}

func (f *FakeRunner) Stream(ctx context.Context, cmd Command, onLine func([]byte)) (Result, error) {
	f.record(cmd)
	result, err := f.Handler(cmd)
	// Sem erro, o processo rodou. Com erro, vale o que o handler disser: o
	// padrão é um processo que não começou.
	result.Exited = result.Exited || err == nil
	if !result.Exited {
		// Como o runner real: sem processo, não há saída, só o erro do início.
		return result, err
	}
	for _, line := range strings.Split(strings.TrimRight(string(result.Stdout), "\n"), "\n") {
		if ctx.Err() != nil {
			// Como o processo morto de verdade, que não sai com código 0.
			if result.ExitCode == 0 {
				result.ExitCode = -1
			}
			return result, ctx.Err()
		}
		if line != "" {
			onLine([]byte(line))
		}
	}
	return result, err
}
