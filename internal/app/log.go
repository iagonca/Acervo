package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// maxLogSize é o tamanho a partir do qual o log antigo vira desktop.log.1
// ao abrir o app. Um só arquivo anterior basta para investigar problemas.
const maxLogSize = 1 << 20

// Logger grava linhas com data e hora num arquivo, e também no stderr
// (visível ao rodar pelo terminal em desenvolvimento).
type Logger struct {
	mu   sync.Mutex
	file *os.File
}

// OpenLog abre o arquivo de log, girando o anterior se passou do limite.
func OpenLog(path string) (*Logger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogSize {
		os.Rename(path, path+".1")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &Logger{file: file}, nil
}

// Log grava uma linha. Um Logger nulo só escreve no stderr.
func (l *Logger) Log(message string) {
	line := fmt.Sprintf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), message)
	fmt.Fprint(os.Stderr, line)
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.file.WriteString(line)
}

// Close fecha o arquivo.
func (l *Logger) Close() {
	if l != nil {
		l.file.Close()
	}
}
