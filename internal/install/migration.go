package install

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"github.com/iagonca/Acervo/internal/atomicfile"
)

// LegacyTaskName é a tarefa agendada que o Instalar.bat antigo registrava.
const LegacyTaskName = `Homilias\Sincronizar homilias`

// ErrNoLegacyInstall indica que não há instalação antiga nesta máquina.
var ErrNoLegacyInstall = errors.New("nenhuma instalação antiga encontrada")

// Legacy descreve a instalação antiga (pasta do projeto com os .bat).
type Legacy struct {
	ProjectDir string
}

// ConfigFile é o config.json antigo, com as chaves em português, que o
// núcleo novo lê sem conversão.
func (l Legacy) ConfigFile() string { return filepath.Join(l.ProjectDir, "config.json") }

// taskXML é o pedaço do XML do Agendador que interessa.
type taskXML struct {
	Actions struct {
		Exec []struct {
			Command          string `xml:"Command"`
			Arguments        string `xml:"Arguments"`
			WorkingDirectory string `xml:"WorkingDirectory"`
		} `xml:"Exec"`
	} `xml:"Actions"`
}

// ParseTaskXML extrai a pasta do projeto do XML de "schtasks /query /xml".
//
// O schtasks escreve em UTF-16 com BOM, e o XML declara encoding UTF-16, que
// o encoding/xml não aceita sozinho. O texto é convertido para UTF-8 e a
// declaração é ignorada.
func ParseTaskXML(data []byte) (string, error) {
	text, err := decodeUTF16(data)
	if err != nil {
		return "", err
	}
	decoder := xml.NewDecoder(strings.NewReader(text))
	decoder.CharsetReader = func(_ string, input io.Reader) (io.Reader, error) { return input, nil }

	var task taskXML
	if err := decoder.Decode(&task); err != nil {
		return "", fmt.Errorf("XML da tarefa ilegível: %w", err)
	}
	for _, action := range task.Actions.Exec {
		if action.WorkingDirectory != "" {
			return action.WorkingDirectory, nil
		}
		// Sem pasta de trabalho, o script (…\executar.py) diz onde está.
		script := strings.Trim(action.Arguments, `" `)
		if strings.HasSuffix(strings.ToLower(script), "executar.py") {
			return windowsDir(script), nil
		}
	}
	return "", errors.New("a tarefa não aponta para a pasta do projeto")
}

// windowsDir corta o último componente de um caminho do Windows. Não usa
// filepath.Dir porque os testes rodam fora do Windows, onde "\" não é
// separador, e o caminho sempre vem do Agendador do Windows.
func windowsDir(path string) string {
	if i := strings.LastIndexAny(path, `\/`); i > 0 {
		return path[:i]
	}
	return path
}

func decodeUTF16(data []byte) (string, error) {
	if len(data) < 2 || !(data[0] == 0xFF && data[1] == 0xFE) {
		// Sem BOM de UTF-16 LE, trata como UTF-8.
		return string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})), nil
	}
	body := data[2:]
	if len(body)%2 != 0 {
		return "", errors.New("UTF-16 com tamanho ímpar")
	}
	units := make([]uint16, len(body)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(body[i*2:])
	}
	return string(utf16.Decode(units)), nil
}

// ImportConfig copia o config.json antigo para o lugar do novo, se ainda não
// houver um novo. O núcleo traduz as chaves antigas na primeira leitura.
func ImportConfig(legacy Legacy, target string) (bool, error) {
	if _, err := os.Stat(target); err == nil {
		return false, nil
	}
	data, err := os.ReadFile(legacy.ConfigFile())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, atomicfile.Write(target, data, 0o644)
}
