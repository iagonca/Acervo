// Package components baixa, confere e extrai os componentes que o app instala:
// o yt-dlp, o Deno, o ffmpeg e as versões novas do próprio app.
//
// Nada aqui sabe de onde cada componente vem nem onde ele fica; isso é da
// instalação. Este pacote só garante que o arquivo chegou inteiro, é o
// esperado e foi extraído sem escapar da pasta de destino.
package components

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// maxDownloadSize passa com folga do maior componente, o ffmpeg, que tem
	// cerca de 120 MB.
	maxDownloadSize = 300 << 20
	// maxFetchSize limita o que é lido direto para a memória: listas de
	// versões, hashes e assinaturas.
	maxFetchSize = 8 << 20
)

var (
	// ErrUnexpectedStatus é devolvido quando o servidor responde sem ser 200.
	ErrUnexpectedStatus = errors.New("resposta inesperada do servidor")
	// ErrChecksumMismatch indica arquivo corrompido ou adulterado.
	ErrChecksumMismatch = errors.New("o arquivo baixado não confere com o hash esperado")

	errTooLarge = errors.New("arquivo maior que o permitido")
	errNotHTTPS = errors.New("endereço sem HTTPS recusado")
)

// NewHTTPClient cria o cliente usado em todas as consultas e downloads. Ele só
// fala HTTPS, inclusive nos redirecionamentos.
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: httpsOnly{http.DefaultTransport}}
}

type httpsOnly struct{ next http.RoundTripper }

func (t httpsOnly) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme != "https" {
		return nil, errNotHTTPS
	}
	return t.next.RoundTrip(request)
}

// ProgressFunc recebe os bytes baixados e o total (-1 quando desconhecido).
type ProgressFunc func(done, total int64)

func get(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("baixar %s: %w", url, err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("%w: %s ao baixar %s", ErrUnexpectedStatus, response.Status, url)
	}
	return response, nil
}

// ReadLimited lê um corpo de resposta pequeno, recusando um grande demais.
func ReadLimited(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxFetchSize+1))
	if err == nil && len(data) > maxFetchSize {
		err = errTooLarge
	}
	return data, err
}

// Fetch baixa um arquivo pequeno para a memória.
func Fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	response, err := get(ctx, client, url)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return ReadLimited(response.Body)
}

// Download grava o conteúdo de url em destination.
//
// O arquivo é escrito ao lado, com sufixo .part, e só troca de nome no fim.
// Um download interrompido nunca deixa um arquivo pela metade no lugar do
// bom.
func Download(ctx context.Context, client *http.Client, url, destination string, progress ProgressFunc) error {
	response, err := get(ctx, client, url)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	partial := destination + ".part"
	file, err := os.Create(partial)
	if err != nil {
		return err
	}
	var reader io.Reader = response.Body
	if progress != nil {
		reader = &progressReader{reader: reader, total: response.ContentLength, report: progress}
	}
	written, copyErr := io.Copy(file, io.LimitReader(reader, maxDownloadSize+1))
	if copyErr == nil && written > maxDownloadSize {
		copyErr = errTooLarge
	}
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(partial)
		return fmt.Errorf("gravar %s: %w", filepath.Base(destination), errors.Join(copyErr, closeErr))
	}
	return os.Rename(partial, destination)
}

// DownloadVerified baixa um arquivo e só o deixa em destination se ele tiver o
// SHA-256 esperado.
func DownloadVerified(ctx context.Context, client *http.Client, url, expected, destination string, progress ProgressFunc) error {
	if err := Download(ctx, client, url, destination, progress); err != nil {
		return err
	}
	actual, err := SHA256File(destination)
	if err == nil && !strings.EqualFold(actual, expected) {
		err = fmt.Errorf("%w (%s)", ErrChecksumMismatch, filepath.Base(destination))
	}
	if err != nil {
		os.Remove(destination)
	}
	return err
}

// progressInterval espaça os avisos de andamento: um download grande faz
// milhares de leituras, e cada aviso vira uma atualização da tela.
const progressInterval = 200 * time.Millisecond

type progressReader struct {
	reader     io.Reader
	done       int64
	total      int64
	report     ProgressFunc
	lastReport time.Time
}

func (p *progressReader) Read(buffer []byte) (int, error) {
	n, err := p.reader.Read(buffer)
	p.done += int64(n)
	if now := time.Now(); err != nil || p.done == p.total || now.Sub(p.lastReport) >= progressInterval {
		p.lastReport = now
		p.report(p.done, p.total)
	}
	return n, err
}

// SHA256File calcula o hash de um arquivo, em hexadecimal minúsculo.
func SHA256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// ParseChecksum acha o hash de um arquivo numa lista no formato do sha256sum
// ("hash  nome" por linha).
func ParseChecksum(content, fileName string) (string, error) {
	for line := range strings.Lines(content) {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == fileName {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("hash de %s não encontrado na lista", fileName)
}
