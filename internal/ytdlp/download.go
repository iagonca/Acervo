package ytdlp

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"math"
	"path/filepath"
	"regexp"
	"strings"
)

// DownloadRequest é o download de um link, que pode ser de uma playlist.
type DownloadRequest struct {
	URL         string
	Destination string
	// PartialDir é onde ficam os arquivos incompletos.
	PartialDir string
	// Archive é o registro de baixados, usado com Options.SkipDownloaded.
	Archive string
	Options Options
	// Extra são as opções avançadas, já conferidas por ParseExtra.
	Extra []string
}

// EventKind diz o que aconteceu num download.
type EventKind string

const (
	EventItem     EventKind = "item"     // começou um vídeo
	EventProgress EventKind = "progress" // andamento
	EventStage    EventKind = "stage"    // pós-processamento
	EventDone     EventKind = "done"     // arquivo pronto
	EventSkipped  EventKind = "skipped"  // já estava no registro de baixados
	EventWarning  EventKind = "warning"
	EventError    EventKind = "error"
)

// Event é um acontecimento de um download.
type Event struct {
	Kind         EventKind
	ID, Title    string
	Index, Count int
	Percent      *float64
	Downloaded   int64
	Total        int64
	Speed        int64
	ETA          int
	Stage        string
	File         string
	Message      string
}

// stages dá nomes estáveis aos pós-processadores do yt-dlp.
var stages = map[string]string{
	"Merger":         "merging",
	"ExtractAudio":   "extracting_audio",
	"EmbedThumbnail": "embedding_thumbnail",
	"EmbedSubtitle":  "embedding_subtitles",
	"Metadata":       "embedding_metadata",
	"SponsorBlock":   "sponsorblock",
	"ModifyChapters": "sponsorblock",
	"VideoRemuxer":   "remuxing",
	"VideoConvertor": "converting",
	"MoveFiles":      "moving",
}

var archivedPattern = regexp.MustCompile(`^\[download\] (\S+): .*has already been recorded in the archive$`)

// eventArguments pedem ao yt-dlp uma linha em JSON por acontecimento. O
// marcador é sorteado: a saída também tem texto com títulos de vídeos, e um
// título com quebra de linha não pode se passar por uma dessas linhas.
func eventArguments(marker string) []string {
	return []string{
		// O aviso de vídeo já registrado só existe no texto comum, que o
		// --print silenciaria.
		"--no-quiet", "--no-simulate", "--progress", "--newline", "--progress-delta", "0.5",
		"--print", "before_dl:" + marker + `{"event":"item","info":%(.{id,title,playlist_index,n_entries})j}`,
		"--print", "after_move:" + marker + `{"event":"done","info":%(.{id,title,filepath})j}`,
		"--progress-template", "download:" + marker + `{"event":"progress","info":%(info.{id,title})j,` +
			`"progress":%(progress.{status,downloaded_bytes,total_bytes,total_bytes_estimate,speed,eta})j}`,
		"--progress-template", "postprocess:" + marker + `{"event":"stage","info":%(info.{id,title})j,` +
			`"progress":%(progress.{status,postprocessor})j}`,
	}
}

func (r DownloadRequest) arguments() []string {
	arguments := []string{
		"--windows-filenames",
		// Numa playlist, um vídeo que falha não interrompe os outros.
		"--ignore-errors",
		"--paths", r.Destination,
		"--paths", "temp:" + r.PartialDir,
	}
	arguments = append(arguments, r.Options.arguments()...)
	if r.Options.SkipDownloaded {
		arguments = append(arguments, "--download-archive", r.Archive)
	}
	return append(arguments, r.Extra...)
}

// Download baixa um link e avisa cada acontecimento por onEvent. As falhas
// dos vídeos chegam como EventError; o erro devolvido é só o de não
// conseguir rodar o yt-dlp, ou o do cancelamento.
func (c Client) Download(ctx context.Context, request DownloadRequest, onEvent func(Event)) error {
	marker := rand.Text()
	command, err := c.command(append(eventArguments(marker), request.arguments()...), request.URL)
	if err != nil {
		return err
	}
	command.MergeStderr = true

	failed, downloaded := false, false
	var messages []string
	var lastLine []byte
	result, err := c.Runner.Stream(ctx, command, func(line []byte) {
		event, recognized := parseEvent(line, marker)
		if recognized {
			switch event.Kind {
			case EventError:
				failed = true
				messages = append(messages, event.Message)
			case EventDone:
				downloaded = true
			}
			onEvent(event)
		} else if len(bytes.TrimSpace(line)) > 0 {
			lastLine = line
		}
	})
	if err != nil {
		return err
	}
	if result.ExitCode != 0 && !failed {
		message := errorFrom(lastLine).Message
		messages = append(messages, message)
		onEvent(Event{Kind: EventError, Message: message})
	}
	// Uma playlist conta uma vez só, e um vídeo baixado basta para mostrar que o
	// yt-dlp funciona.
	if downloaded {
		c.reportDownload()
	} else {
		c.reportFailure(strings.Join(messages, "\n"))
	}
	return nil
}

func parseEvent(line []byte, marker string) (Event, bool) {
	if _, data, found := bytes.Cut(line, []byte(marker)); found {
		return decodeEvent(data)
	}
	text := strings.TrimSpace(strings.ToValidUTF8(string(line), "�"))
	if message, found := strings.CutPrefix(text, "ERROR: "); found {
		return Event{Kind: EventError, Message: message}, true
	}
	if message, found := strings.CutPrefix(text, "WARNING: "); found {
		return Event{Kind: EventWarning, Message: message}, true
	}
	if match := archivedPattern.FindStringSubmatch(text); match != nil {
		return Event{Kind: EventSkipped, ID: match[1]}, true
	}
	return Event{}, false
}

func decodeEvent(data []byte) (Event, bool) {
	var line struct {
		Event EventKind `json:"event"`
		Info  struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Index int    `json:"playlist_index"`
			Count int    `json:"n_entries"`
			File  string `json:"filepath"`
		} `json:"info"`
		// Os tamanhos estimados e o tempo restante podem vir com decimais.
		Progress struct {
			Status        string  `json:"status"`
			Downloaded    float64 `json:"downloaded_bytes"`
			Total         float64 `json:"total_bytes"`
			Estimate      float64 `json:"total_bytes_estimate"`
			Speed         float64 `json:"speed"`
			ETA           float64 `json:"eta"`
			Postprocessor string  `json:"postprocessor"`
		} `json:"progress"`
	}
	if err := json.Unmarshal(data, &line); err != nil {
		return Event{}, false
	}
	event := Event{Kind: line.Event, ID: line.Info.ID, Title: line.Info.Title}
	switch progress := line.Progress; line.Event {
	case EventItem:
		event.Index, event.Count = line.Info.Index, line.Info.Count
	case EventDone:
		event.File = filepath.Clean(line.Info.File)
	case EventStage:
		// "Concat" é uma etapa da playlist inteira, e não de um vídeo.
		if progress.Status != "started" || progress.Postprocessor == "Concat" {
			return Event{}, false
		}
		event.Stage = cmp.Or(stages[progress.Postprocessor], strings.ToLower(progress.Postprocessor))
	case EventProgress:
		total := cmp.Or(progress.Total, progress.Estimate)
		event.Downloaded, event.Total = int64(math.Round(progress.Downloaded)), int64(math.Round(total))
		event.Speed, event.ETA = int64(math.Round(progress.Speed)), int(math.Round(progress.ETA))
		var percent float64
		switch {
		case progress.Status == "finished":
			percent = 100
		case progress.Status != "downloading":
			return Event{}, false
		case progress.Downloaded == 0 || total == 0:
			return event, true
		default:
			percent = math.Round(progress.Downloaded*1000/total) / 10
		}
		event.Percent = &percent
	default:
		return Event{}, false
	}
	return event, true
}
