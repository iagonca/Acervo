package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// python devolve um interpretador para os testes que rodam processo de
// verdade, ou pula o teste se não houver.
func python(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"python3", "python"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Skip("python não encontrado no PATH")
	return ""
}

func script(t *testing.T, code string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "service.py")
	if err := os.WriteFile(path, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunCapturesOutputExitCodeAndEnv(t *testing.T) {
	cmd := Command{
		Program: python(t),
		Args: []string{script(t, `import os, sys, json
print("log antes")
print(json.dumps({"config": os.environ["TEST_CONFIG"], "arg": sys.argv[1]}))
sys.exit(2)`), "status"},
		Env: []string{"TEST_CONFIG=/tmp/c.json"},
	}
	result, err := ExecRunner{}.Run(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 2 {
		t.Fatalf("código de saída = %d", result.ExitCode)
	}
	var data struct{ Config, Arg string }
	if err := LastJSON(result.Stdout, &data); err != nil {
		t.Fatal(err)
	}
	if data.Config != "/tmp/c.json" || data.Arg != "status" {
		t.Fatalf("dados = %+v", data)
	}
}

func TestStreamDeliversLinesAsTheyArrive(t *testing.T) {
	cmd := Command{
		Program: python(t),
		Args: []string{script(t, `import sys, time
for i in range(3):
    print(f'{{"event": "progress", "n": {i}}}', flush=True)
    time.sleep(0.05)`)},
	}
	var lines []string
	var arrivals []time.Time
	_, err := ExecRunner{}.Stream(context.Background(), cmd, func(line []byte) {
		lines = append(lines, string(line))
		arrivals = append(arrivals, time.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 || !strings.Contains(lines[2], `"n": 2`) {
		t.Fatalf("linhas = %v", lines)
	}
	// Se as linhas só chegassem no fim, viriam todas no mesmo instante.
	if arrivals[2].Sub(arrivals[0]) < 50*time.Millisecond {
		t.Fatal("as linhas não chegaram enquanto o processo rodava")
	}
}

func TestStreamMergesStderrWhenAsked(t *testing.T) {
	cmd := Command{
		Program:     python(t),
		Args:        []string{script(t, `import sys; print("a", flush=True); print("b", file=sys.stderr, flush=True)`)},
		MergeStderr: true,
	}
	var lines []string
	ExecRunner{}.Stream(context.Background(), cmd, func(line []byte) { lines = append(lines, strings.TrimSpace(string(line))) })
	if strings.Join(lines, "") != "ab" {
		t.Fatalf("linhas = %v", lines)
	}
}

func TestStreamPassesStdin(t *testing.T) {
	cmd := Command{
		Program: python(t),
		Args:    []string{script(t, `import sys; print(sys.stdin.read().upper())`)},
		Stdin:   strings.NewReader("pedido"),
	}
	var got string
	ExecRunner{}.Stream(context.Background(), cmd, func(line []byte) { got = string(line) })
	if got != "PEDIDO" {
		t.Fatalf("stdin não chegou: %q", got)
	}
}

func TestCancelKillsProcessAndChildren(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "child-survived")
	cmd := Command{
		Program: python(t),
		Args: []string{script(t, `import subprocess, sys, time
subprocess.Popen([sys.executable, "-c",
    "import time; time.sleep(1.5); open('`+filepath.ToSlash(marker)+`', 'w').write('x')"])
print("started", flush=True)
time.sleep(30)`)},
	}
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	_, err := ExecRunner{}.Stream(ctx, cmd, func(line []byte) { cancel() })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("esperava context.Canceled, veio %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("o cancelamento não encerrou o processo")
	}
	time.Sleep(2 * time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("o processo filho sobreviveu ao cancelamento")
	}
}

func TestLastJSON(t *testing.T) {
	var data map[string]int
	if err := LastJSON([]byte("log\n{\"a\": 1}\n\n"), &data); err != nil || data["a"] != 1 {
		t.Fatalf("LastJSON = %v, %v", data, err)
	}
	if err := LastJSON([]byte("  \n"), &data); err == nil {
		t.Fatal("saída vazia deveria dar erro")
	}
	if err := LastJSON([]byte("não é json"), &data); err == nil {
		t.Fatal("saída sem JSON deveria dar erro")
	}
}

func TestFakeRunnerRecordsAndStreams(t *testing.T) {
	fake := &FakeRunner{Handler: func(cmd Command) (Result, error) {
		return Result{Stdout: []byte("a\nb\n")}, nil
	}}
	var lines []string
	fake.Stream(context.Background(), Command{Program: "yt-dlp"}, func(l []byte) { lines = append(lines, string(l)) })
	if len(lines) != 2 || len(fake.Calls()) != 1 {
		t.Fatalf("linhas = %v, chamadas = %d", lines, len(fake.Calls()))
	}
}
