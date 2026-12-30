// Package homilies são as regras do acervo de homilias: numeração, escolha do
// que baixar, estado, calendário litúrgico e relatórios.
//
// A pasta de destino manda. O estado e a configuração são relidos do disco a
// cada operação, e quem chama garante que só uma operação que grava roda por
// vez (ver modules/homilies).
package homilies

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/iagonca/Acervo/internal/atomicfile"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// recentCount é quantos vídeos aparecem na conferência de uma playlist.
const recentCount = 5

// Service oferece as operações sobre o acervo.
type Service struct {
	// ConfigFile é o config.json das homilias.
	ConfigFile string
	// DataDir é onde fica o estado quando a configuração não diz.
	DataDir string
	// ReadVideoID lê o ID do YouTube gravado num arquivo de vídeo.
	ReadVideoID func(ctx context.Context, path string) (string, error)
	// Log recebe o andamento da sincronização, uma linha por vez.
	Log func(string)
	Now func() time.Time

	youtube YouTube
	// files serializa a leitura e a gravação dos arquivos. No Windows, trocar
	// um arquivo que outra goroutine está lendo falharia.
	files sync.Mutex
}

// New cria o serviço.
func New(youtube YouTube, configFile, dataDir string) *Service {
	return &Service{youtube: youtube, ConfigFile: configFile, DataDir: dataDir}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) readConfig() (Config, error) {
	s.files.Lock()
	defer s.files.Unlock()
	config, changed, err := readConfig(s.ConfigFile, s.DataDir)
	if err != nil || !changed || config.DestinationDir == "" {
		return config, err
	}
	return config, atomicfile.WriteJSON(s.ConfigFile, config)
}

// Files lista os arquivos que guardam a configuração e o estado, existam ou
// não, sem gravar nada.
func (s *Service) Files() []string {
	files := []string{s.ConfigFile}
	config, _, err := readConfig(s.ConfigFile, s.DataDir)
	if err != nil {
		config.DataDir = s.DataDir
	}
	return append(files, config.stateFile(), filepath.Join(config.DataDir, legacyStateFile))
}

// Check confere se a configuração e o estado estão legíveis, sem gravar nada.
func (s *Service) Check() error {
	config, _, err := readConfig(s.ConfigFile, s.DataDir)
	if err != nil {
		return err
	}
	data, source, err := readStateFile(config.stateFile())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil {
		_, err = decodeState(data)
	}
	if err != nil {
		return fmt.Errorf("ler %s: %w", filepath.Base(source), err)
	}
	return nil
}

// load lê a configuração completa e o estado.
func (s *Service) load() (Config, *state, error) {
	config, err := s.readConfig()
	if err != nil {
		return Config{}, nil, err
	}
	if config.DestinationDir == "" {
		return Config{}, nil, ErrIncompleteConfig
	}
	s.files.Lock()
	defer s.files.Unlock()
	current, err := readState(config.stateFile())
	return config, current, err
}

func (s *Service) saveState(config Config, current *state) error {
	s.files.Lock()
	defer s.files.Unlock()
	return atomicfile.WriteJSON(config.stateFile(), current)
}

func (s *Service) saveConfig(config Config) error {
	s.files.Lock()
	defer s.files.Unlock()
	return atomicfile.WriteJSON(s.ConfigFile, config)
}

// updateState aplica uma alteração ao estado e grava.
func (s *Service) updateState(change func(*state)) error {
	config, current, err := s.load()
	if err != nil {
		return err
	}
	change(current)
	return s.saveState(config, current)
}

// -- consultas ----------------------------------------------------------------

// Status resume o acervo, sem ir à rede.
func (s *Service) Status() (Status, error) {
	config, current, err := s.load()
	if err != nil {
		return Status{}, err
	}
	library, err := scanFolder(config.DestinationDir)
	if err != nil {
		return Status{}, err
	}
	status := Status{
		DestinationDir: config.DestinationDir,
		PlaylistURL:    config.PlaylistURL,
		Files:          len(library),
		NextNumber:     library.nextNumber().String(),
		KnownIDs:       len(current.Downloaded),
		Pending:        len(current.Pending),
		Unavailable:    len(current.Unavailable),
		Ignored:        len(current.Ignored),
		LastRun:        current.LastRun,
		LastListingAt:  current.LastListingAt,
		NeedsAnchor:    len(library) > 0 && len(current.Downloaded) == 0,
	}
	if highest := library.highest(); highest != nil {
		status.Latest = &Latest{Number: highest.Number.String(), Title: highest.Title, FileName: highest.FileName,
			Path: filepath.Join(config.DestinationDir, highest.FileName)}
		if day, known := parseLiturgicalDay(highest.Title); known {
			status.Latest.LiturgicalDay = day.readable()
		}
	}
	for _, gap := range findGaps(library) {
		status.Gaps = append(status.Gaps, gap.readable())
	}
	return status, nil
}

func readableLiturgicalDay(title string) string {
	if day, ok := parseLiturgicalDay(title); ok {
		return day.readable()
	}
	return ""
}

// Library devolve tudo o que está na pasta, no estado e na última listagem.
func (s *Service) Library() (Library, error) {
	config, current, err := s.load()
	if err != nil {
		return Library{}, err
	}
	scanned, err := scanFolder(config.DestinationDir)
	if err != nil {
		return Library{}, err
	}
	idByFile := map[string]string{}
	for _, videoID := range slices.Sorted(maps.Keys(current.Downloaded)) {
		if name := current.Downloaded[videoID].FileName; name != "" {
			idByFile[name] = videoID
		}
	}

	library := Library{Counts: map[string]int{}, LastListingAt: current.LastListingAt}
	add := func(item LibraryItem) {
		item.LiturgicalDay = readableLiturgicalDay(item.Title)
		library.Items = append(library.Items, item)
		library.Counts[item.Status]++
	}
	for _, item := range scanned {
		videoID := idByFile[item.FileName]
		add(LibraryItem{
			Status: ItemDownloaded, ID: videoID, Number: item.Number.String(), Title: item.Title,
			FileName: item.FileName, Path: filepath.Join(config.DestinationDir, item.FileName),
			Size: max(item.Size, 0), UploadDate: current.Downloaded[videoID].UploadDate,
		})
	}
	for _, videoID := range slices.Sorted(maps.Keys(current.Pending)) {
		record := current.Pending[videoID]
		add(LibraryItem{
			Status: ItemPending, ID: videoID, Title: record.Title, Attempts: record.Attempts,
			Error: record.LastError, LastAttempt: record.LastAttempt,
		})
	}
	for _, videoID := range slices.Sorted(maps.Keys(current.Unavailable)) {
		add(LibraryItem{Status: ItemUnavailable, ID: videoID,
			Title: current.listedTitle(videoID), Error: current.Unavailable[videoID]})
	}
	for _, videoID := range slices.Sorted(maps.Keys(current.Ignored)) {
		add(LibraryItem{Status: ItemIgnored, ID: videoID, Title: current.Ignored[videoID]})
	}
	for index, entry := range current.LastListing {
		if _, pending := current.Pending[entry.ID]; pending || current.isKnown(entry.ID) {
			continue
		}
		add(LibraryItem{Status: ItemNotDownloaded, ID: entry.ID, Title: entry.Title, Position: index + 1})
	}
	for _, gap := range findGaps(scanned) {
		library.Gaps = append(library.Gaps, Gap{Day: gap.Day.readable(), After: gap.After.String(), Readable: gap.readable()})
	}
	return library, nil
}

func listedOptions(entries []ytdlp.Entry, limit int) []Entry {
	var options []Entry
	for _, entry := range entries[:min(len(entries), limit)] {
		options = append(options, Entry{ID: entry.ID, Title: cmp.Or(entry.Title, entry.ID)})
	}
	return options
}

// CheckPlaylist confere um link de playlist (usa a rede).
func (s *Service) CheckPlaylist(ctx context.Context, link string) (PlaylistInfo, error) {
	url, err := NormalizePlaylistURL(link)
	if err != nil {
		return PlaylistInfo{}, err
	}
	playlist, err := s.youtube.ListPlaylist(ctx, url)
	if err != nil {
		return PlaylistInfo{}, err
	}
	return PlaylistInfo{URL: url, Title: playlist.Title, Channel: playlist.Channel,
		Total: cmp.Or(playlist.Declared, len(playlist.Entries)), Recent: listedOptions(playlist.Entries, recentCount)}, nil
}

// -- configuração -------------------------------------------------------------

// SetPlaylist troca a playlist de origem. Com homilias na pasta, a troca pede
// nova ancoragem: sem ela, a playlist inteira pareceria inédita.
func (s *Service) SetPlaylist(link string) (PlaylistChange, error) {
	url, err := NormalizePlaylistURL(link)
	if err != nil {
		return PlaylistChange{}, err
	}
	config, current, err := s.load()
	if err != nil {
		return PlaylistChange{}, err
	}
	previous, err := NormalizePlaylistURL(config.PlaylistURL)
	changed := err != nil || previous != url
	library, err := scanFolder(config.DestinationDir)
	if err != nil {
		return PlaylistChange{}, err
	}
	config.PlaylistURL = url
	if err := s.saveConfig(config); err != nil {
		return PlaylistChange{}, err
	}
	if changed {
		current.LastListing, current.LastListingAt = []listedEntry{}, ""
		if err := s.saveState(config, current); err != nil {
			return PlaylistChange{}, err
		}
		s.log("Playlist trocada para " + url)
	}
	return PlaylistChange{PlaylistURL: url, Changed: changed, NeedsAnchor: changed && len(library) > 0}, nil
}

// SetDestination define a pasta das homilias, inclusive na primeira vez.
func (s *Service) SetDestination(directory string) error {
	if !filepath.IsAbs(directory) {
		return errors.New("Informe o caminho completo da pasta.")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("Não foi possível usar a pasta: %w", err)
	}
	config, err := s.readConfig()
	if err != nil {
		return err
	}
	config.DestinationDir = filepath.Clean(directory)
	return s.saveConfig(config)
}

// SetManualNumber fixa o número de um vídeo ou, com number vazio, desfaz.
func (s *Service) SetManualNumber(videoID, number string) error {
	config, _, err := s.load()
	if err != nil {
		return err
	}
	if number == "" {
		delete(config.ManualNumbers, videoID)
	} else {
		parsed, ok := parseManualNumber(number)
		if !ok {
			return errors.New("Número inválido. Use só algarismos, com uma letra opcional no fim (ex.: 1558a).")
		}
		config.ManualNumbers[videoID] = parsed.String()
	}
	return s.saveConfig(config)
}

// -- ações sobre os vídeos ----------------------------------------------------

// Retry zera as tentativas de um vídeo e desfaz o "fora do ar".
func (s *Service) Retry(videoID string) error {
	return s.updateState(func(current *state) { current.release(videoID) })
}

// Ignore faz o app nunca baixar o vídeo.
func (s *Service) Ignore(videoID string) error {
	return s.updateState(func(current *state) {
		current.ignore(videoID, cmp.Or(current.Pending[videoID].Title, current.listedTitle(videoID), videoID))
	})
}

// Unignore volta a considerar o vídeo.
func (s *Service) Unignore(videoID string) error {
	return s.updateState(func(current *state) { delete(current.Ignored, videoID) })
}

// -- ancoragem e reconstrução -------------------------------------------------

// AnchorOptions devolve o maior arquivo da pasta e todas as entradas da
// playlist (usa a rede).
func (s *Service) AnchorOptions(ctx context.Context) (AnchorOptions, error) {
	config, _, err := s.load()
	if err != nil {
		return AnchorOptions{}, err
	}
	library, err := scanFolder(config.DestinationDir)
	if err != nil {
		return AnchorOptions{}, err
	}
	highest := library.highest()
	if highest == nil {
		return AnchorOptions{}, fmt.Errorf("A pasta %s está vazia: não é preciso indicar o ponto de partida.", config.DestinationDir)
	}
	entries, err := s.listPlaylist(ctx, config.PlaylistURL)
	if err != nil {
		return AnchorOptions{}, err
	}
	return AnchorOptions{HighestNumber: highest.Number.String(), HighestFileName: highest.FileName,
		Options: listedOptions(entries, len(entries)), BatchLimit: config.SafetyLimit}, nil
}

// Anchor marca como resolvido tudo da âncora para trás na playlist (usa a
// rede).
//
// Os arquivos antigos não têm o ID do YouTube, e os títulos mudaram de
// formato, então casá-los seria chute. A pessoa diz uma vez qual vídeo é o de
// maior número. Os números dos anteriores são aproximados e só servem para
// diagnóstico; os IDs, que evitam baixar de novo, são exatos.
func (s *Service) Anchor(ctx context.Context, videoID string) (AnchorResult, error) {
	return s.AnchorFromPreview(ctx, videoID, "", -1)
}

// AnchorFromPreview verifica se a pasta e a posição confirmada continuam iguais.
// Só permite recuperar em lotes os IDs anteriores à posição conferida na tela.
func (s *Service) AnchorFromPreview(ctx context.Context, videoID, file string, before int) (AnchorResult, error) {
	config, current, err := s.load()
	if err != nil {
		return AnchorResult{}, err
	}
	entries, err := s.listPlaylist(ctx, config.PlaylistURL)
	if err != nil {
		return AnchorResult{}, err
	}
	library, err := scanFolder(config.DestinationDir)
	if err != nil {
		return AnchorResult{}, err
	}
	highest := library.highest()
	if highest == nil {
		return AnchorResult{}, errors.New("A pasta de destino está vazia — não é preciso indicar o ponto de partida. Rode a sincronização normal.")
	}
	position := slices.IndexFunc(entries, func(e ytdlp.Entry) bool { return e.ID == videoID })
	if position < 0 {
		return AnchorResult{}, fmt.Errorf("O vídeo %s não está na playlist.", videoID)
	}
	// A playlist repete vídeos, e a escolha pode ter sido a segunda cópia: por isso
	// a conferência é do ID naquela posição.
	if before >= 0 && (file != highest.FileName || before >= len(entries) || entries[before].ID != videoID) {
		return AnchorResult{}, errors.New("A pasta ou a playlist mudou. Reabra o ponto de partida e confira a homilia novamente.")
	}
	if entries[position].Title == "" || entries[position].Title == videoID {
		return AnchorResult{}, errors.New("Este vídeo está sem título. Escolha a homilia pelo título do arquivo.")
	}
	// Ao corrigir uma escolha, desfaça apenas as marcações estimadas. Um
	// download real ou identificado nos metadados continua valendo.
	current.CatchUp = nil
	for _, e := range entries[:position] {
		if current.Downloaded[e.ID].Origin == originAnchor {
			delete(current.Downloaded, e.ID)
		}
		if before >= 0 && !current.isKnown(e.ID) && (position > config.SafetyLimit || position > config.RecoveryWindow) {
			if current.CatchUp == nil {
				current.CatchUp = make(map[string]bool)
			}
			current.CatchUp[e.ID] = true
		}
	}
	number := highest.Number
	for _, entry := range entries[position:] {
		delete(current.CatchUp, entry.ID)
		if old, ok := current.Downloaded[entry.ID]; !ok || old.Origin == originAnchor {
			title := cmp.Or(entry.Title, entry.ID)
			current.Downloaded[entry.ID] = downloadRecord{Number: number.String(), Title: title, Origin: originAnchor}
		}
		number = Number{Value: number.Value - 1}
	}
	current.recordListing(entries, timestamp(s.now()))
	if err := s.saveState(config, current); err != nil {
		return AnchorResult{}, err
	}
	result := AnchorResult{Marked: len(entries) - position, Anchor: videoID, AnchorNumber: highest.Number.String()}
	s.log(fmt.Sprintf("Ancoragem: %d vídeos marcados como resolvidos, a partir de %s = nº %s.",
		result.Marked, result.Anchor, result.AnchorNumber))
	return result, nil
}

// Rebuild refaz o mapa de vídeo para arquivo lendo os metadados dos .mp4, e
// devolve quantos reconheceu.
//
// Abrir cada arquivo faz o OneDrive baixar os que estão só na nuvem. Por isso
// só roda quando a pessoa pede.
func (s *Service) Rebuild(ctx context.Context) (int, error) {
	config, current, err := s.load()
	if err != nil {
		return 0, err
	}
	library, err := scanFolder(config.DestinationDir)
	if err != nil {
		return 0, err
	}
	recovered := 0
	for _, item := range library {
		videoID, err := s.ReadVideoID(ctx, filepath.Join(config.DestinationDir, item.FileName))
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		if err != nil || videoID == "" {
			continue
		}
		current.Downloaded[videoID] = downloadRecord{Number: item.Number.String(), Title: item.Title,
			FileName: item.FileName, Origin: originRebuild, UploadDate: current.Downloaded[videoID].UploadDate}
		recovered++
	}
	s.log(fmt.Sprintf("Reconstrução: %d arquivo(s) com ID embutido reconhecido(s).", recovered))
	return recovered, s.saveState(config, current)
}
