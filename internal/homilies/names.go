package homilies

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// O acervo segue o formato "NNNN - Título.mp4". O número é a única fonte de
// verdade da ordem: é dele que sai a numeração do próximo download, e não de
// um contador guardado, que poderia dessincronizar.
var fileNamePattern = regexp.MustCompile(`^(\d{3,5})([a-z]?)[\s\p{Z}]*-[\s\p{Z}]*(.+)$`)

var manualNumberPattern = regexp.MustCompile(`^(\d{3,5})([a-z]?)$`)

// Number é o número de uma homilia. O sufixo de letra ("1558a") encaixa uma
// homilia recuperada com atraso sem renumerar as seguintes, o que obrigaria o
// OneDrive a reenviar os arquivos e quebraria links já compartilhados.
type Number struct {
	Value  int
	Suffix string
}

func (n Number) String() string { return fmt.Sprintf("%04d%s", n.Value, n.Suffix) }

// Compare ordena por valor e depois por sufixo: 1558 < 1558a < 1559.
func (n Number) Compare(other Number) int {
	return cmp.Or(cmp.Compare(n.Value, other.Value), cmp.Compare(n.Suffix, other.Suffix))
}

func (n Number) next() Number { return Number{Value: n.Value + 1} }

// parseFileName interpreta um nome sem extensão. O que estiver fora do padrão
// é ignorado por quem chama, em vez de adivinhado.
func parseFileName(name string) (Number, string, bool) {
	match := fileNamePattern.FindStringSubmatch(strings.TrimSpace(name))
	if match == nil {
		return Number{}, "", false
	}
	value, _ := strconv.Atoi(match[1]) // o padrão só aceita algarismos
	return Number{Value: value, Suffix: match[2]}, strings.TrimSpace(match[3]), true
}

// parseManualNumber lê o número digitado pela pessoa.
func parseManualNumber(text string) (Number, bool) {
	match := manualNumberPattern.FindStringSubmatch(strings.ToLower(strings.TrimSpace(text)))
	if match == nil {
		return Number{}, false
	}
	value, _ := strconv.Atoi(match[1])
	return Number{Value: value, Suffix: match[2]}, true
}

// numberer distribui números a uma sequência de downloads, a partir do maior
// que está na pasta.
type numberer struct {
	next   Number
	manual map[string]string
}

// label é o número que o vídeo receberá, sem ainda consumi-lo.
func (n *numberer) label(videoID string) string {
	return cmp.Or(n.manual[videoID], n.next.String())
}

// confirm avança a sequência. Só é chamado depois do sucesso: um download que
// falhou não pode consumir um número. Um número manual ocupa um buraco e
// também não consome.
func (n *numberer) confirm(videoID string) {
	if n.manual[videoID] == "" {
		n.next = n.next.next()
	}
}
