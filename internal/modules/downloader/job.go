package downloader

import (
	"time"

	"github.com/iagonca/Acervo/internal/ytdlp"
)

// Request é o pedido que a interface envia. Options tem só o que a pessoa
// escolheu; o resto vem da predefinição (ver ytdlp.ParseOptions).
type Request struct {
	URLs        []string       `json:"urls"`
	Destination string         `json:"destination"`
	Preset      string         `json:"preset"`
	Options     map[string]any `json:"options,omitempty"`
	ExtraArgs   string         `json:"extra_args,omitempty"`
}

// JobState é a situação de um pedido na fila.
type JobState string

const (
	JobQueued    JobState = "queued"
	JobRunning   JobState = "running"
	JobDone      JobState = "done"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"
	// JobInterrupted marca pedidos que estavam rodando quando o app fechou.
	// Não são retomados sozinhos: a pessoa decide se tenta de novo.
	JobInterrupted JobState = "interrupted"
)

// Finished diz se o pedido não vai mais mudar.
func (s JobState) Finished() bool {
	return s != JobQueued && s != JobRunning
}

// Item é um vídeo dentro de um pedido (um link de playlist vira vários).
type Item struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Index      int      `json:"index,omitempty"`
	Count      int      `json:"count,omitempty"`
	Percent    *float64 `json:"percent,omitempty"`
	Downloaded int64    `json:"downloaded,omitempty"`
	Total      int64    `json:"total,omitempty"`
	Speed      int64    `json:"speed,omitempty"`
	ETA        int      `json:"eta,omitempty"`
	Stage      string   `json:"stage,omitempty"`
	File       string   `json:"file,omitempty"`
	Done       bool     `json:"done,omitempty"`
	Skipped    bool     `json:"skipped,omitempty"`
}

// Job é um pedido na fila ou no histórico.
type Job struct {
	ID         string    `json:"id"`
	Request    Request   `json:"request"`
	State      JobState  `json:"state"`
	CreatedAt  time.Time `json:"created_at"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	CurrentURL string    `json:"current_url,omitempty"`
	Items      []*Item   `json:"items"`
	Errors     []string  `json:"errors,omitempty"`
	Warnings   []string  `json:"warnings,omitempty"`
	OK         int       `json:"ok"`
	Failed     int       `json:"failed"`
	Skipped    int       `json:"skipped"`
}

func (j *Job) clone() Job {
	copy := *j
	copy.Items = make([]*Item, len(j.Items))
	for i, item := range j.Items {
		itemCopy := *item
		copy.Items[i] = &itemCopy
	}
	copy.Errors = append([]string(nil), j.Errors...)
	copy.Warnings = append([]string(nil), j.Warnings...)
	copy.Request.URLs = append([]string(nil), j.Request.URLs...)
	return copy
}

// HasFiles diz se algum item terminou com arquivo, que a tela abre direto.
func (j Job) HasFiles() bool {
	for _, item := range j.Items {
		if item.Done && item.File != "" {
			return true
		}
	}
	return false
}

func (j *Job) item(id string) *Item {
	for _, item := range j.Items {
		if item.ID == id {
			return item
		}
	}
	item := &Item{ID: id}
	j.Items = append(j.Items, item)
	return item
}

// maxMessages limita avisos e erros guardados por pedido: uma playlist
// inteira fora do ar não pode inchar o histórico.
const maxMessages = 50

func appendLimited(list []string, message string) []string {
	if len(list) >= maxMessages {
		return list
	}
	return append(list, message)
}

// apply atualiza o pedido com um acontecimento do download.
func (j *Job) apply(e ytdlp.Event) {
	switch e.Kind {
	case ytdlp.EventWarning:
		j.Warnings = appendLimited(j.Warnings, e.Message)
		return
	case ytdlp.EventError:
		j.Errors = appendLimited(j.Errors, e.Message)
		return
	}
	item := j.item(e.ID)
	if e.Title != "" {
		item.Title = e.Title
	}
	switch e.Kind {
	case ytdlp.EventItem:
		item.Index, item.Count = e.Index, e.Count
	case ytdlp.EventProgress:
		item.Percent, item.Downloaded, item.Total, item.Speed, item.ETA =
			e.Percent, e.Downloaded, e.Total, e.Speed, e.ETA
		if item.Stage == "" {
			item.Stage = "downloading"
		}
	case ytdlp.EventStage:
		item.Stage = e.Stage
	case ytdlp.EventDone:
		item.Done, item.File, item.Stage = true, e.File, "done"
		j.OK++
	case ytdlp.EventSkipped:
		item.Skipped, item.Stage = true, "skipped"
		j.Skipped++
	}
}
