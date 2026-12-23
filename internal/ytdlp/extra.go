package ytdlp

import (
	"errors"
	"fmt"
	"strings"
)

// allowedOptions são as opções do yt-dlp aceitas no campo de opções
// avançadas. O valor diz se a opção recebe um argumento.
//
// Ficam de fora as que rodam comandos ou programas, carregam código ou
// configuração, leem ou gravam em outros caminhos e enfraquecem a conexão.
var allowedOptions = map[string]bool{
	// Formato
	"--format": true, "--format-sort": true, "--format-sort-force": false,
	"--prefer-free-formats": false, "--check-formats": false,
	"--video-multistreams": false, "--audio-multistreams": false,
	"--merge-output-format": true, "--remux-video": true, "--recode-video": true,
	"--extract-audio": false, "--audio-format": true, "--audio-quality": true, "--keep-video": false,
	// Legendas e capas
	"--write-subs": false, "--no-write-subs": false, "--write-auto-subs": false, "--no-write-auto-subs": false,
	"--embed-subs": false, "--no-embed-subs": false,
	"--sub-langs": true, "--sub-format": true, "--convert-subs": true,
	"--write-thumbnail": false, "--no-write-thumbnail": false, "--write-all-thumbnails": false,
	"--embed-thumbnail": false, "--no-embed-thumbnail": false, "--convert-thumbnails": true,
	// Informações e capítulos
	"--embed-metadata": false, "--no-embed-metadata": false,
	"--embed-chapters": false, "--no-embed-chapters": false,
	"--write-description": false, "--write-info-json": false,
	"--split-chapters": false, "--remove-chapters": true, "--force-keyframes-at-cuts": false,
	"--sponsorblock-remove": true, "--sponsorblock-mark": true, "--no-sponsorblock": false,
	// O que baixar
	"--playlist-items": true, "--playlist-reverse": false, "--playlist-random": false, "--lazy-playlist": false,
	"--yes-playlist": false, "--no-playlist": false, "--download-sections": true,
	"--date": true, "--dateafter": true, "--datebefore": true, "--match-filters": true,
	"--min-filesize": true, "--max-filesize": true, "--age-limit": true, "--live-from-start": false,
	// Nomes e arquivos
	"--restrict-filenames": false, "--trim-filenames": true, "--mtime": false, "--no-mtime": false,
	"--no-overwrites": false, "--force-overwrites": false,
	// Rede
	"--limit-rate": true, "--throttled-rate": true, "--concurrent-fragments": true,
	"--retries": true, "--fragment-retries": true, "--socket-timeout": true,
	"--sleep-requests": true, "--sleep-interval": true, "--max-sleep-interval": true, "--sleep-subtitles": true,
	"--force-ipv4": false, "--force-ipv6": false,
}

var shortOptions = map[string]string{
	"-f": "--format", "-S": "--format-sort", "-x": "--extract-audio", "-k": "--keep-video",
	"-I": "--playlist-items", "-r": "--limit-rate", "-N": "--concurrent-fragments", "-R": "--retries",
	"-w": "--no-overwrites", "-4": "--force-ipv4", "-6": "--force-ipv6",
}

// ParseExtra confere o texto das opções avançadas e devolve os argumentos.
//
// Só vale o nome completo da opção: o yt-dlp aceita abreviações, e
// "--exec-b" também executa comandos. O valor vai colado em "--opção=valor"
// para nunca ser lido como outra opção.
func ParseExtra(text string) ([]string, error) {
	words, err := splitWords(text)
	if err != nil {
		return nil, fmt.Errorf("opções avançadas mal formadas: %w", err)
	}
	var result []string
	for i := 0; i < len(words); i++ {
		name, value, hasValue := strings.Cut(words[i], "=")
		if long, short := shortOptions[name]; short {
			name = long
		}
		takesValue, allowed := allowedOptions[name]
		switch {
		case !allowed:
			return nil, fmt.Errorf("a opção avançada %q não é aceita pelo app. Use o nome completo, como --sub-format", name)
		case !takesValue && hasValue:
			return nil, fmt.Errorf("a opção avançada %s não recebe valor", name)
		case !takesValue:
			result = append(result, name)
			continue
		case !hasValue:
			i++
			if i == len(words) {
				return nil, fmt.Errorf("falta o valor da opção avançada %s", name)
			}
			value = words[i]
		}
		result = append(result, name+"="+value)
	}
	return result, nil
}

// splitWords separa o texto como um terminal faria: aspas agrupam e a barra
// invertida protege o caractere seguinte.
func splitWords(text string) ([]string, error) {
	var words []string
	var word strings.Builder
	var quote rune
	started, escaped := false, false
	for _, c := range text {
		switch {
		case escaped:
			// Entre aspas duplas, a barra só protege as aspas e ela mesma.
			if quote == '"' && c != '"' && c != '\\' {
				word.WriteByte('\\')
			}
			word.WriteRune(c)
			escaped = false
		case c == '\\' && quote != '\'':
			started, escaped = true, true
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				word.WriteRune(c)
			}
		case c == '"' || c == '\'':
			started, quote = true, c
		case strings.ContainsRune(" \t\r\n", c):
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		default:
			started = true
			word.WriteRune(c)
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("aspas ou barra sem fechamento")
	}
	if started {
		words = append(words, word.String())
	}
	return words, nil
}
