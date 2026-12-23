// Package process roda programas externos (yt-dlp e ffprobe) como subprocessos.
//
// Dois jeitos de rodar, conforme o que o programa devolve:
//
//   - Run: espera terminar e devolve o stdout inteiro. Serve para os comandos
//     de consulta, que escrevem um objeto JSON na última linha.
//   - Stream: entrega cada linha do stdout assim que ela chega. Serve para o
//     download e a sincronização, que emitem eventos ou log enquanto rodam.
//
// Cancelar o contexto encerra o processo e os filhos dele (o ffmpeg que o
// yt-dlp abre, por exemplo). Como isso é feito depende do sistema: ver
// process_windows.go e process_unix.go.
package process

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
)

// Command é uma chamada: "<Program> <Args...>".
type Command struct {
	Program string
	Args    []string
	// Env é acrescentado ao ambiente do app.
	Env []string
	// OnlyEnv faz de Env o ambiente inteiro: o processo não herda nada do
	// app, inclusive credenciais que estejam em variáveis.
	OnlyEnv bool
	Dir     string
	Stdin   io.Reader
	// MergeStderr faz o Stream entregar também as linhas do stderr.
	MergeStderr bool
}

// Result é o que um comando devolveu.
type Result struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	// Exited diz se o processo chegou a rodar e terminar. Sem ele, um
	// ExitCode 0 também é o de um processo que nem começou.
	Exited bool
}

// Runner roda comandos. A interface existe para os testes trocarem a
// execução real por uma falsa.
type Runner interface {
	Run(ctx context.Context, cmd Command) (Result, error)
	Stream(ctx context.Context, cmd Command, onLine func(line []byte)) (Result, error)
}

// ExecRunner roda de verdade, com os/exec.
type ExecRunner struct{}

// platformState acompanha um processo do início ao fim, para o que cada
// sistema precisa fazer depois de iniciar (Windows: pôr num Job Object) e
// ao terminar (liberar o Job).
type platformState interface {
	started(command *exec.Cmd)
	finished()
}

func (ExecRunner) build(ctx context.Context, cmd Command) (*exec.Cmd, platformState) {
	command := exec.CommandContext(ctx, cmd.Program, cmd.Args...)
	command.Dir = cmd.Dir
	if cmd.OnlyEnv {
		// Uma lista vazia, e não nil: com nil o os/exec herdaria tudo.
		command.Env = append([]string{}, cmd.Env...)
	} else {
		command.Env = append(os.Environ(), cmd.Env...)
	}
	command.Stdin = cmd.Stdin
	return command, configurePlatform(command)
}

func start(command *exec.Cmd, state platformState, name string) error {
	if err := command.Start(); err != nil {
		return fmt.Errorf("iniciar %s: %w", name, err)
	}
	state.started(command)
	return nil
}

// Run espera o comando terminar. Código de saída diferente de zero não é
// erro aqui: quem chama decide o que ele significa. Erro é só não conseguir rodar.
func (r ExecRunner) Run(ctx context.Context, cmd Command) (Result, error) {
	var stdout, stderr bytes.Buffer
	command, state := r.build(ctx, cmd)
	defer state.finished()
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := start(command, state, cmd.Program); err != nil {
		return Result{}, err
	}
	err := command.Wait()
	return finish(ctx, command, stdout.Bytes(), stderr.Bytes(), err)
}

// Stream entrega cada linha do stdout a onLine, na goroutine de quem chama.
func (r ExecRunner) Stream(ctx context.Context, cmd Command, onLine func(line []byte)) (Result, error) {
	var stderr bytes.Buffer
	command, state := r.build(ctx, cmd)
	defer state.finished()
	command.Stderr = &stderr
	stdout, err := command.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	if cmd.MergeStderr {
		command.Stderr = command.Stdout
	}
	if err := start(command, state, cmd.Program); err != nil {
		return Result{}, err
	}

	scanner := bufio.NewScanner(stdout)
	// Uma linha de log pode trazer um traceback inteiro; 1 MB sobra.
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		onLine(bytes.Clone(scanner.Bytes()))
	}
	// Uma linha maior que o limite para o scanner. Sem esvaziar o resto, o
	// processo ficaria preso escrevendo e o Wait nunca voltaria.
	scanErr := scanner.Err()
	if scanErr != nil {
		io.Copy(io.Discard, stdout)
	}
	err = command.Wait()
	if err == nil && scanErr != nil {
		err = fmt.Errorf("ler a saída de %s: %w", cmd.Program, scanErr)
	}
	return finish(ctx, command, nil, stderr.Bytes(), err)
}

func finish(ctx context.Context, command *exec.Cmd, stdout, stderr []byte, err error) (Result, error) {
	result := Result{Stdout: stdout, Stderr: stderr}
	if command.ProcessState != nil {
		result.ExitCode = command.ProcessState.ExitCode()
		result.Exited = true
	}
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return result, err
	}
	return result, nil
}

// LastJSON decodifica o objeto JSON da última linha não vazia de output.
func LastJSON(output []byte, target any) error {
	text := bytes.TrimSpace(output)
	if len(text) == 0 {
		return errors.New("o programa não devolveu nada")
	}
	line := bytes.TrimSpace(text[bytes.LastIndexByte(text, '\n')+1:])
	if err := json.Unmarshal(line, target); err != nil {
		return fmt.Errorf("a resposta não é JSON: %w", err)
	}
	return nil
}
