// Package downloader é o módulo da tela "Baixar": uma fila de pedidos de
// download, rodados pelo yt-dlp, com histórico e predefinições salvas pela
// pessoa.
package downloader

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iagonca/Acervo/internal/atomicfile"
	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/events"
	"github.com/iagonca/Acervo/internal/modules"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/tray"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// Topic é o tópico dos eventos deste módulo.
const Topic = "downloader"

// historyLimit é quantos pedidos terminados ficam guardados.
const historyLimit = 500

// ErrNotFound indica um pedido que não existe (ou já saiu do histórico).
var ErrNotFound = errors.New("pedido não encontrado")

// Deps são as dependências do módulo.
type Deps struct {
	YtDlp  ytdlp.Client
	Layout paths.Layout
	Config *config.Store
	Bus    *events.Bus
	Log    func(string)
	OpenUI func(path string)
	Now    func() time.Time
}

// Module é a fila de downloads.
type Module struct {
	deps Deps

	mu      sync.Mutex
	jobs    []*Job // do mais antigo para o mais novo
	cancels map[string]context.CancelFunc
	wake    chan struct{}
	counter int
	ctx     context.Context
	// active conta os pedidos rodando, até o histórico ser gravado.
	active sync.WaitGroup
	// saving serializa as gravações do histórico: sem ela, uma cópia tirada
	// antes poderia ser gravada depois e sobrescrever uma mais nova.
	saving sync.Mutex
}

// New cria o módulo e carrega o histórico. Pedidos que estavam na fila ou
// rodando quando o app fechou voltam como "interrompidos".
func New(deps Deps) *Module {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Log == nil {
		deps.Log = func(string) {}
	}
	if deps.Bus == nil {
		deps.Bus = &events.Bus{}
	}
	m := &Module{deps: deps, cancels: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	m.loadHistory()
	return m
}

func (m *Module) Name() string  { return "downloader" }
func (m *Module) Title() string { return "Baixar" }

// Start liga o laço que tira pedidos da fila.
func (m *Module) Start(ctx context.Context) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	go func() {
		for {
			m.dispatch()
			select {
			case <-ctx.Done():
				return
			case <-m.wake:
			}
		}
	}()
	m.signal()
}

// Wait espera os pedidos em andamento terminarem (inclusive a gravação do
// histórico). Ao fechar o app, cancele o contexto de Start e chame Wait.
func (m *Module) Wait() { m.active.Wait() }

func (m *Module) signal() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Module) publish() { m.deps.Bus.Publish(Topic, nil) }

// concurrency é quantos pedidos rodam ao mesmo tempo.
func (m *Module) concurrency() int {
	if m.deps.Config == nil {
		return 1
	}
	return m.deps.Config.Get().Downloader.Concurrency
}

// dispatch inicia pedidos da fila até o limite de simultâneos.
func (m *Module) dispatch() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx == nil {
		return
	}
	for _, job := range m.jobs {
		if len(m.cancels) >= m.concurrency() {
			return
		}
		if job.State != JobQueued {
			continue
		}
		jobCtx, cancel := context.WithCancel(m.ctx)
		m.cancels[job.ID] = cancel
		job.State, job.StartedAt = JobRunning, m.deps.Now()
		m.active.Add(1)
		go m.run(jobCtx, job)
	}
}

// -- pedidos ----------------------------------------------------------------

// DefaultDestination é a pasta padrão: a das preferências ou, sem ela,
// a pasta Downloads do usuário.
func (m *Module) DefaultDestination() string {
	if m.deps.Config != nil {
		if dir := m.deps.Config.Get().Downloader.DefaultDestination; dir != "" {
			return dir
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Downloads")
}

// ValidateDestination confere que o caminho é absoluto e que a pasta existe
// ou pode ser criada.
func ValidateDestination(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		return "", errors.New("informe o caminho completo da pasta de destino")
	}
	path = filepath.Clean(path)
	if err := os.MkdirAll(path, 0o755); err != nil {
		return "", fmt.Errorf("não foi possível usar a pasta: %w", err)
	}
	return path, nil
}

// SplitURLs aceita o texto da caixa de links: um por linha, espaços e
// linhas vazias ignorados, repetidos removidos.
func SplitURLs(text string) []string {
	seen := map[string]bool{}
	var urls []string
	for _, field := range strings.Fields(text) {
		if !seen[field] {
			seen[field] = true
			urls = append(urls, field)
		}
	}
	return urls
}

// parseChoices confere as escolhas de um pedido ou de uma predefinição.
func parseChoices(preset string, overrides map[string]any, extraArgs string) (ytdlp.Options, []string, error) {
	options, err := ytdlp.ParseOptions(preset, overrides)
	if err != nil {
		return ytdlp.Options{}, nil, err
	}
	extra, err := ytdlp.ParseExtra(extraArgs)
	return options, extra, err
}

// Enqueue valida e põe um pedido na fila.
func (m *Module) Enqueue(request Request) (Job, error) {
	if len(request.URLs) == 0 {
		return Job{}, errors.New("informe pelo menos um link")
	}
	if request.Destination == "" {
		request.Destination = m.DefaultDestination()
	}
	destination, err := ValidateDestination(request.Destination)
	if err != nil {
		return Job{}, err
	}
	request.Destination = destination
	request.Preset = cmp.Or(request.Preset, ytdlp.DefaultPreset)
	if _, _, err := parseChoices(request.Preset, request.Options, request.ExtraArgs); err != nil {
		return Job{}, err
	}

	m.mu.Lock()
	m.counter++
	now := m.deps.Now()
	job := &Job{
		ID:        fmt.Sprintf("%d-%d", now.UnixMilli(), m.counter),
		Request:   request,
		State:     JobQueued,
		CreatedAt: now,
		Items:     []*Item{},
	}
	m.jobs = append(m.jobs, job)
	snapshot := job.clone()
	m.mu.Unlock()

	m.saveHistory()
	m.publish()
	m.signal()
	return snapshot, nil
}

// Cancel tira da fila ou interrompe um pedido.
func (m *Module) Cancel(id string) error {
	m.mu.Lock()
	job := m.find(id)
	if job == nil {
		m.mu.Unlock()
		return ErrNotFound
	}
	if job.State == JobQueued {
		job.State, job.FinishedAt = JobCancelled, m.deps.Now()
	}
	cancel := m.cancels[id]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.saveHistory()
	m.publish()
	return nil
}

// Retry põe de novo na fila o mesmo pedido de um que terminou.
func (m *Module) Retry(id string) (Job, error) {
	m.mu.Lock()
	job := m.find(id)
	if job == nil {
		m.mu.Unlock()
		return Job{}, ErrNotFound
	}
	request := job.clone().Request
	m.mu.Unlock()
	return m.Enqueue(request)
}

// Remove apaga um pedido terminado do histórico.
func (m *Module) Remove(id string) error {
	m.mu.Lock()
	for i, job := range m.jobs {
		if job.ID == id && job.State.Finished() {
			m.jobs = append(m.jobs[:i], m.jobs[i+1:]...)
			m.mu.Unlock()
			m.saveHistory()
			m.publish()
			return nil
		}
	}
	m.mu.Unlock()
	return ErrNotFound
}

// ClearFinished apaga todos os pedidos terminados.
func (m *Module) ClearFinished() {
	m.mu.Lock()
	kept := m.jobs[:0]
	for _, job := range m.jobs {
		if !job.State.Finished() {
			kept = append(kept, job)
		}
	}
	m.jobs = kept
	m.mu.Unlock()
	m.saveHistory()
	m.publish()
}

// Jobs devolve os pedidos, do mais novo para o mais antigo.
func (m *Module) Jobs() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	jobs := make([]Job, 0, len(m.jobs))
	for i := len(m.jobs) - 1; i >= 0; i-- {
		jobs = append(jobs, m.jobs[i].clone())
	}
	return jobs
}

// Job devolve um pedido.
func (m *Module) Job(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if job := m.find(id); job != nil {
		return job.clone(), nil
	}
	return Job{}, ErrNotFound
}

func (m *Module) find(id string) *Job {
	for _, job := range m.jobs {
		if job.ID == id {
			return job
		}
	}
	return nil
}

// -- execução ------------------------------------------------------------

func (m *Module) run(ctx context.Context, job *Job) {
	defer m.active.Done()
	m.publish()
	m.mu.Lock()
	request := job.clone().Request
	m.mu.Unlock()

	err := m.execute(ctx, job, request)

	m.mu.Lock()
	delete(m.cancels, job.ID)
	job.FinishedAt = m.deps.Now()
	job.CurrentURL = ""
	switch {
	case errors.Is(err, context.Canceled) && m.ctx.Err() != nil:
		// Foi o app fechando, não a pessoa cancelando.
		job.State = JobInterrupted
	case errors.Is(err, context.Canceled):
		job.State = JobCancelled
	case err != nil:
		job.State = JobFailed
		job.Errors = appendLimited(job.Errors, err.Error())
	case job.Failed > 0:
		job.State = JobFailed
	default:
		job.State = JobDone
	}
	m.mu.Unlock()

	m.saveHistory()
	m.publish()
	m.signal()
}

// execute baixa os links em sequência. Um que falha não impede os seguintes.
func (m *Module) execute(ctx context.Context, job *Job, request Request) error {
	options, extra, err := parseChoices(request.Preset, request.Options, request.ExtraArgs)
	if err != nil {
		return err
	}
	for _, url := range request.URLs {
		m.mu.Lock()
		job.CurrentURL = url
		m.mu.Unlock()

		failed := false
		err := m.deps.YtDlp.Download(ctx, ytdlp.DownloadRequest{
			URL: url, Destination: request.Destination,
			PartialDir: m.deps.Layout.DownloaderPartial(), Archive: m.deps.Layout.DownloaderArchive(),
			Options: options, Extra: extra,
		}, func(event ytdlp.Event) {
			failed = failed || event.Kind == ytdlp.EventError
			m.mu.Lock()
			job.apply(event)
			m.mu.Unlock()
			m.publish()
		})
		if err != nil {
			return err
		}
		if failed {
			m.mu.Lock()
			job.Failed++
			m.mu.Unlock()
		}
	}
	return nil
}

// Inspect consulta o que um link contém.
func (m *Module) Inspect(ctx context.Context, url string) (ytdlp.Inspection, error) {
	return m.deps.YtDlp.Inspect(ctx, url)
}

// -- bandeja --------------------------------------------------------------

// Status resume a fila para a bandeja.
func (m *Module) Status() modules.Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	running, queued := 0, 0
	for _, job := range m.jobs {
		switch job.State {
		case JobRunning:
			running++
		case JobQueued:
			queued++
		}
	}
	if running == 0 {
		return modules.Status{Health: modules.HealthIdle}
	}
	summary := fmt.Sprintf("Baixando %d pedido(s)", running)
	if queued > 0 {
		summary += fmt.Sprintf(", %d na fila", queued)
	}
	return modules.Status{Health: modules.HealthBusy, Summary: summary}
}

// MenuItems são os itens do módulo no menu da bandeja.
func (m *Module) MenuItems() []tray.Item {
	return []tray.Item{{Title: "Baixar vídeos…", OnClick: func() {
		if m.deps.OpenUI != nil {
			m.deps.OpenUI("/downloads")
		}
	}}}
}

// -- histórico ------------------------------------------------------------

// readList lê uma lista gravada em JSON. Sem o arquivo, a lista é vazia.
func readList[T any](path string) ([]T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var list []T
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil {
		return nil, fmt.Errorf("ler %s: %w", filepath.Base(path), err)
	}
	return list, nil
}

// Check confere se o histórico e as predefinições estão legíveis.
func Check(layout paths.Layout) error {
	_, historyErr := readList[*Job](layout.DownloaderHistory())
	_, presetsErr := readList[UserPreset](layout.DownloaderPresets())
	return errors.Join(historyErr, presetsErr)
}

func (m *Module) loadHistory() {
	jobs, err := readList[*Job](m.deps.Layout.DownloaderHistory())
	if err != nil {
		m.deps.Log("histórico de downloads: " + err.Error())
		return
	}
	for _, job := range jobs {
		if !job.State.Finished() {
			job.State = JobInterrupted
		}
		if job.Items == nil {
			job.Items = []*Item{}
		}
	}
	m.jobs = jobs
}

func (m *Module) saveHistory() {
	m.saving.Lock()
	defer m.saving.Unlock()
	m.mu.Lock()
	var jobs []Job
	for _, job := range m.jobs {
		jobs = append(jobs, job.clone())
	}
	m.mu.Unlock()
	if len(jobs) > historyLimit {
		jobs = jobs[len(jobs)-historyLimit:]
	}
	if jobs == nil {
		jobs = []Job{}
	}
	if err := atomicfile.WriteJSON(m.deps.Layout.DownloaderHistory(), jobs); err != nil {
		m.deps.Log("gravar o histórico de downloads: " + err.Error())
	}
}
