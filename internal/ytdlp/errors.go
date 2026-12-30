package ytdlp

import "strings"

// Kind diz o que fazer com uma falha do yt-dlp.
//
// A distinção que importa é entre "o vídeo sumiu", "este vídeo deu errado
// hoje" e "o YouTube não está atendendo ninguém agora". Errar para o lado da
// retentativa é barato; dar por perdido um vídeo que existe é caro.
type Kind int

const (
	// Transient é uma falha deste vídeo que pode passar na próxima tentativa.
	Transient Kind = iota
	// Permanent é um vídeo que não existe mais ou não é acessível.
	Permanent
	// Private é um vídeo fechado. É assim que aparece o que está agendado para
	// ser publicado depois, então não quer dizer que foi perdido.
	Private
	// Blocked é o YouTube recusando este computador: não diz nada sobre o
	// vídeo, e insistir nos seguintes só prolonga o bloqueio.
	Blocked
)

// blockedMarkers vêm antes dos permanentes de propósito: a mensagem de
// limite de acessos do YouTube começa com "Video unavailable".
var blockedMarkers = []string{
	"not a bot",
	"rate-limited by youtube",
	"content isn't available, try again later",
	"http error 429",
	"too many requests",
}

var permanentMarkers = []string{
	"removed by the uploader",
	"video unavailable",
	"this video is unavailable",
	"has been terminated",
	"video has been removed",
	"this video is not available",
	"members-only content",
}

// outdatedMarkers aparecem quando a extração quebra: a primeira é o pedido do
// próprio yt-dlp para atualizar, e a outra é a recusa do YouTube a um endereço
// de vídeo montado do jeito antigo.
var outdatedMarkers = []string{
	"confirm you are on the latest version",
	"http error 403",
}

// Classify interpreta a mensagem de erro do yt-dlp.
func Classify(message string) Kind {
	// O YouTube alterna entre o apóstrofo reto e o tipográfico.
	text := strings.ToLower(strings.ReplaceAll(message, "’", "'"))
	switch {
	case containsAny(text, blockedMarkers):
		return Blocked
	case strings.Contains(text, "private video"):
		return Private
	case containsAny(text, permanentMarkers):
		return Permanent
	}
	return Transient
}

func containsAny(text string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// Error é uma falha relatada pelo yt-dlp.
type Error struct {
	// Message é a última linha de erro, sem o prefixo "ERROR: ".
	Message string
	Kind    Kind
}

func (e *Error) Error() string { return e.Message }

func newError(message string) *Error {
	return &Error{Message: message, Kind: Classify(message)}
}

// errorFrom acha a mensagem no stderr de uma execução que falhou.
func errorFrom(stderr []byte) *Error {
	lines := strings.Split(strings.ToValidUTF8(string(stderr), "�"), "\n")
	last := ""
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if _, message, found := strings.Cut(line, "ERROR: "); found {
			return newError(message)
		}
		if _, message, found := strings.Cut(line, "error: "); found {
			return newError(message)
		}
		if last == "" {
			last = line
		}
	}
	if last == "" {
		last = "o yt-dlp falhou sem dizer o motivo"
	}
	return newError(last)
}
