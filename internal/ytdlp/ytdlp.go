// Package ytdlp conversa com o yt-dlp oficial, que roda como programa
// separado. É o único lugar do app que conhece a linha de comando dele.
//
// O projeto do yt-dlp pede que programas não interpretem o texto comum da
// saída, que muda entre versões. Por isso tudo o que é lido aqui sai de -J,
// --print ou --progress-template, em JSON. A exceção são as mensagens de erro.
package ytdlp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/iagonca/Acervo/internal/process"
)

// Tools são os programas usados numa execução.
type Tools struct {
	// Program é o executável do yt-dlp.
	Program string
	// Deno resolve os desafios em JavaScript do YouTube. Vazio, o yt-dlp
	// procura um no PATH.
	Deno string
	// FFmpegDir tem o ffmpeg e o ffprobe. Vazio, vale o PATH.
	FFmpegDir string
}

// Client roda o yt-dlp.
type Client struct {
	Runner process.Runner
	// Tools é consultado a cada execução: o yt-dlp pode ter sido atualizado.
	Tools func() (Tools, error)
	// OnOutdated é chamado quando uma falha sugere que o YouTube mudou e o
	// yt-dlp em uso ficou velho.
	OnOutdated func()
	// OnDownloaded é chamado a cada download que deu certo.
	OnDownloaded func()
}

// failure monta o erro de uma execução que falhou.
func (c Client) failure(stderr []byte) *Error {
	err := errorFrom(stderr)
	c.reportFailure(err.Message)
	return err
}

func (c Client) reportFailure(message string) {
	if c.OnOutdated != nil && containsAny(strings.ToLower(message), outdatedMarkers) {
		c.OnOutdated()
	}
}

func (c Client) reportDownload() {
	if c.OnDownloaded != nil {
		c.OnDownloaded()
	}
}

// Entry é um vídeo como aparece na listagem de uma playlist.
type Entry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

var videoIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Playlist é a listagem rasa de uma playlist.
type Playlist struct {
	Title    string
	Channel  string
	Declared int
	Entries  []Entry
}

// Video são os dados de um vídeo consultado individualmente.
type Video struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	UploadDate string `json:"upload_date"`
}

// commonArguments abrem toda execução.
func commonArguments(tools Tools) []string {
	arguments := []string{
		// Nem um arquivo de configuração nem um plugin deixado na máquina
		// pode mudar o que o app pediu.
		"--ignore-config",
		"--no-plugin-dirs",
		// Sem isto, no Windows as mensagens sairiam na página de código do
		// sistema.
		"--encoding", "utf-8",
	}
	if tools.Deno != "" {
		arguments = append(arguments, "--no-js-runtimes", "--js-runtimes", "deno:"+tools.Deno)
	}
	if tools.FFmpegDir != "" {
		arguments = append(arguments, "--ffmpeg-location", tools.FFmpegDir)
	}
	return arguments
}

// inheritedVariables são as que o yt-dlp, o Deno e o ffmpeg precisam: pastas
// do sistema e da pessoa (inclusive para ler cookies do navegador) e proxy.
var inheritedVariables = []string{
	"PATH", "HOME", "LANG", "LC_ALL", "TMPDIR",
	"SystemRoot", "SystemDrive", "windir", "ComSpec", "PATHEXT", "TEMP", "TMP",
	"USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "ProgramData",
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
	"http_proxy", "https_proxy", "all_proxy", "no_proxy",
}

// Environment é o ambiente reduzido com que o app roda programas externos.
func Environment() []string {
	var result []string
	for _, name := range inheritedVariables {
		if value, defined := os.LookupEnv(name); defined {
			result = append(result, name+"="+value)
		}
	}
	return result
}

// command monta uma execução sobre um link.
func (c Client) command(arguments []string, url string) (process.Command, error) {
	tools, err := c.Tools()
	if err != nil {
		return process.Command{}, err
	}
	all := append(commonArguments(tools), arguments...)
	// Depois de "--" nada é lido como opção, nem um ID que comece com "-".
	all = append(all, "--", url)
	return process.Command{Program: tools.Program, Args: all, Env: Environment(), OnlyEnv: true}, nil
}

// query roda o yt-dlp até o fim, sem os avisos, que ninguém leria.
func (c Client) query(ctx context.Context, arguments []string, url string) (process.Result, error) {
	command, err := c.command(append([]string{"--no-warnings"}, arguments...), url)
	if err != nil {
		return process.Result{}, err
	}
	return c.Runner.Run(ctx, command)
}

// Version devolve a versão do yt-dlp.
func (c Client) Version(ctx context.Context) (string, error) {
	tools, err := c.Tools()
	if err != nil {
		return "", err
	}
	result, err := c.Runner.Run(ctx, process.Command{
		Program: tools.Program, Args: []string{"--ignore-config", "--no-plugin-dirs", "--version"},
		Env: Environment(), OnlyEnv: true,
	})
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		return "", c.failure(result.Stderr)
	}
	return strings.TrimSpace(string(result.Stdout)), nil
}

// ListPlaylist lista uma playlist sem consultar cada vídeo.
//
// O título de cada vídeo vem da página da playlist, que o YouTube traduz para
// o idioma pedido. Pedir português devolve o título original das homilias.
// Quem chama confere Declared: a lista pode vir incompleta sem erro.
func (c Client) ListPlaylist(ctx context.Context, url string) (Playlist, error) {
	result, err := c.query(ctx, []string{
		"--quiet", "--ignore-errors", "--flat-playlist",
		"--extractor-args", "youtube:lang=pt", "--dump-single-json",
	}, url)
	if err != nil {
		return Playlist{}, err
	}
	var info *struct {
		Title    string   `json:"title"`
		Channel  string   `json:"channel"`
		Uploader string   `json:"uploader"`
		Count    int      `json:"playlist_count"`
		Entries  []*Entry `json:"entries"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(result.Stdout), &info); err != nil || info == nil {
		return Playlist{}, c.failure(result.Stderr)
	}
	playlist := Playlist{Title: info.Title, Channel: cmp.Or(info.Channel, info.Uploader), Declared: info.Count}
	for _, entry := range info.Entries {
		// O ID vira parte de endereços no app e no YouTube. Um fora do formato
		// é descartado.
		if entry != nil && videoIDPattern.MatchString(entry.ID) {
			playlist.Entries = append(playlist.Entries, *entry)
		}
	}
	// Com --ignore-errors uma playlist que não abriu pode vir vazia. Lista
	// vazia com erro é erro, para ninguém concluir que não há nada novo.
	if len(playlist.Entries) == 0 && result.ExitCode != 0 {
		return Playlist{}, c.failure(result.Stderr)
	}
	return playlist, nil
}

// FetchVideo consulta um vídeo: título no idioma original e data.
func (c Client) FetchVideo(ctx context.Context, url string) (Video, error) {
	result, err := c.query(ctx, []string{
		"--quiet", "--no-playlist", "--skip-download", "--print", "%(.{id,title,upload_date})j",
	}, url)
	if err != nil {
		return Video{}, err
	}
	if result.ExitCode != 0 {
		return Video{}, c.failure(result.Stderr)
	}
	var video Video
	if err := process.LastJSON(result.Stdout, &video); err != nil {
		return Video{}, fmt.Errorf("consultar o vídeo: %w", err)
	}
	return video, nil
}

// FileRequest é o download de um vídeo para um arquivo mp4.
type FileRequest struct {
	URL string
	// Directory é onde o arquivo e os parciais são gravados.
	Directory string
	// Template é o nome do arquivo, no formato do yt-dlp.
	Template string
	Format   string
}

// ErrNoFile indica um download que terminou sem um arquivo .mp4.
var ErrNoFile = errors.New("o download terminou sem produzir um .mp4")

// DownloadFile baixa um vídeo e devolve o caminho do arquivo pronto.
//
// --embed-metadata grava a URL de origem no campo "comment" do arquivo. É o
// que permite reconstruir o estado lendo os próprios .mp4 depois.
func (c Client) DownloadFile(ctx context.Context, request FileRequest) (string, error) {
	arguments := []string{
		"--quiet", "--no-simulate", "--no-playlist",
		"--format", request.Format,
		"--merge-output-format", "mp4",
		"--windows-filenames",
		"--embed-metadata",
		// A data do arquivo é a do download, como sempre foi no acervo.
		"--no-mtime",
		"--paths", request.Directory,
		"--output", request.Template,
		"--print", "after_move:%(.{filepath})j",
	}
	result, err := c.query(ctx, arguments, request.URL)
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		return "", c.failure(result.Stderr)
	}
	var file struct {
		Path string `json:"filepath"`
	}
	// Sem versão em mp4, o yt-dlp pode entregar outro formato, que a pasta das
	// homilias não reconheceria.
	if err := process.LastJSON(result.Stdout, &file); err != nil || !strings.EqualFold(filepath.Ext(file.Path), ".mp4") {
		return "", ErrNoFile
	}
	c.reportDownload()
	return filepath.Clean(file.Path), nil
}
