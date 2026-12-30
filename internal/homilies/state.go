package homilies

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/iagonca/Acervo/internal/atomicfile"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// Como um vídeo entrou no acervo. Útil para diagnosticar o estado.
const (
	originDownload = "download"
	originAnchor   = "anchor"
	originRebuild  = "rebuild"
)

const messageLimit = 300

// legacyStateFile é o nome do estado na versão 1.x do serviço.
const legacyStateFile = "estado.json"

type downloadRecord struct {
	Number   string `json:"number"`
	Title    string `json:"title"`
	FileName string `json:"file_name"`
	Origin   string `json:"origin"`
	// UploadDate é AAAAMMDD, vazia no acervo que veio da ancoragem.
	UploadDate string `json:"upload_date"`
}

func (r *downloadRecord) UnmarshalJSON(data []byte) error {
	type plain downloadRecord
	record := plain{Origin: originDownload}
	if _, err := decodeWithLegacy(data, legacyDownloadKeys, &record); err != nil {
		return err
	}
	switch record.Origin {
	case "ancora":
		record.Origin = originAnchor
	case "reconstrucao":
		record.Origin = originRebuild
	}
	*r = downloadRecord(record)
	return nil
}

type pendingRecord struct {
	Title       string `json:"title"`
	Attempts    int    `json:"attempts"`
	LastError   string `json:"last_error"`
	LastAttempt string `json:"last_attempt"`
}

func (r *pendingRecord) UnmarshalJSON(data []byte) error {
	type plain pendingRecord
	_, err := decodeWithLegacy(data, legacyPendingKeys, (*plain)(r))
	return err
}

type listedEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (e *listedEntry) UnmarshalJSON(data []byte) error {
	type plain listedEntry
	_, err := decodeWithLegacy(data, legacyListedKeys, (*plain)(e))
	return err
}

// state é o que o app sabe sobre cada vídeo da playlist.
//
// Ele não manda na numeração, que sai da pasta, e o mapa de vídeo para
// arquivo pode ser refeito lendo os .mp4. O que só existe aqui são as
// pendências e os vídeos ignorados.
type state struct {
	// CatchUp são os vídeos que a pessoa já aprovou recuperar: vêm em lotes, sem
	// contar no limite que protege contra novidades demais.
	CatchUp     map[string]bool           `json:"catch_up,omitempty"`
	Downloaded  map[string]downloadRecord `json:"downloaded"`
	Pending     map[string]pendingRecord  `json:"pending"`
	Unavailable map[string]string         `json:"unavailable"`
	Ignored     map[string]string         `json:"ignored"`
	LastRun     string                    `json:"last_run"`
	// LastListing deixa a biblioteca mostrar o que ainda não foi baixado sem
	// ir à rede.
	LastListing   []listedEntry `json:"last_listing"`
	LastListingAt string        `json:"last_listing_at"`
}

func newState() *state {
	return &state{
		Downloaded:  map[string]downloadRecord{},
		Pending:     map[string]pendingRecord{},
		Unavailable: map[string]string{},
		Ignored:     map[string]string{},
		LastListing: []listedEntry{},
	}
}

// isKnown diz se o vídeo já está resolvido: baixado, fora do ar ou ignorado.
func (s *state) isKnown(videoID string) bool {
	_, downloaded := s.Downloaded[videoID]
	_, unavailable := s.Unavailable[videoID]
	_, ignored := s.Ignored[videoID]
	return downloaded || unavailable || ignored
}

func (s *state) listedTitle(videoID string) string {
	for _, entry := range s.LastListing {
		if entry.ID == videoID {
			return entry.Title
		}
	}
	return ""
}

func (s *state) recordDownload(videoID string, record downloadRecord) {
	delete(s.CatchUp, videoID)
	s.Downloaded[videoID] = record
	delete(s.Pending, videoID)
}

// recordFailure transforma a falha em pendência, para o vídeo não ser
// esquecido enquanto a numeração segue sem ele.
func (s *state) recordFailure(videoID, title, message, at string) pendingRecord {
	record, exists := s.Pending[videoID]
	if !exists {
		record.Title = title
	}
	record.Attempts++
	record.LastError = truncate(message, messageLimit)
	record.LastAttempt = at
	s.Pending[videoID] = record
	return record
}

func (s *state) recordUnavailable(videoID, reason string) {
	s.Unavailable[videoID] = truncate(reason, messageLimit)
	delete(s.Pending, videoID)
}

func (s *state) ignore(videoID, title string) {
	s.Ignored[videoID] = title
	delete(s.Pending, videoID)
}

// release zera as tentativas e desfaz o "fora do ar".
func (s *state) release(videoID string) {
	delete(s.Pending, videoID)
	delete(s.Unavailable, videoID)
}

// releasePublished devolve à fila o que a versão 1.0.0 deu por perdido quando
// ainda estava agendado. Ter título na listagem indica que já foi publicado.
func (s *state) releasePublished(entries []ytdlp.Entry) {
	for _, entry := range entries {
		if entry.Title == "" || !strings.Contains(strings.ToLower(s.Unavailable[entry.ID]), "private video") {
			continue
		}
		delete(s.Unavailable, entry.ID)
		if !s.isKnown(entry.ID) {
			if s.CatchUp == nil {
				s.CatchUp = map[string]bool{}
			}
			s.CatchUp[entry.ID] = true
		}
	}
}

func (s *state) recordListing(entries []ytdlp.Entry, at string) {
	s.LastListing = make([]listedEntry, len(entries))
	for i, entry := range entries {
		s.LastListing[i] = listedEntry(entry)
	}
	s.LastListingAt = at
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// readStateFile lê o arquivo do estado, ou o estado.json da versão 1.x se o
// atual ainda não existir. Devolve também qual dos dois foi lido.
func readStateFile(path string) (data []byte, source string, err error) {
	data, err = os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		path = filepath.Join(filepath.Dir(path), legacyStateFile)
		data, err = os.ReadFile(path)
	}
	return data, path, err
}

func decodeState(data []byte) (*state, error) {
	loaded := newState()
	_, err := decodeWithLegacy(data, legacyStateKeys, loaded)
	return loaded, err
}

// readState lê o estado. Um arquivo ilegível não trava o app: vira estado
// vazio, e o original é guardado ao lado para dar para investigar.
func readState(path string) (*state, error) {
	data, source, err := readStateFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return newState(), nil
	}
	if err != nil {
		// Existe mas não deu para ler agora. Seguir com estado vazio faria a
		// próxima gravação apagar o que está lá.
		return nil, err
	}
	loaded, err := decodeState(data)
	if err != nil {
		if err := atomicfile.Write(source+".corrupt", data, 0o600); err != nil {
			return nil, err
		}
		return newState(), nil
	}
	return loaded, nil
}
