// Package homilies é o módulo da sincronização de homilias: agenda e roda a
// sincronização, guarda a situação para a bandeja e oferece as ações da
// biblioteca para a interface. As regras do acervo ficam em internal/homilies.
package homilies

import (
	"cmp"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/events"
	"github.com/iagonca/Acervo/internal/homilies"
	"github.com/iagonca/Acervo/internal/modules"
	"github.com/iagonca/Acervo/internal/schedule"
	"github.com/iagonca/Acervo/internal/shell"
	"github.com/iagonca/Acervo/internal/tray"
)

// Topic é o tópico dos eventos deste módulo.
const Topic = "homilies"

// logLines é quantas linhas do log da última sincronização ficam em memória
// para a tela.
const logLines = 300

// ErrBusy indica uma sincronização ou outra ação que grava no estado em
// andamento. Duas ao mesmo tempo gravariam o mesmo state.json, e uma das
// alterações se perderia.
var ErrBusy = errors.New("há uma sincronização ou outra alteração em andamento; tente de novo quando ela terminar")

// errCancelledByUser é a causa do cancelamento pedido pela pessoa, que o
// separa do fechamento do app.
var errCancelledByUser = errors.New("sincronização interrompida")

// startRetry é a espera do agendador depois de uma sincronização que nem
// chegou a começar (a configuração ilegível, por exemplo).
const startRetry = time.Hour

// Run descreve a última sincronização.
type Run struct {
	Started   time.Time `json:"started"`
	Finished  time.Time `json:"finished"`
	Scheduled bool      `json:"scheduled"`
	Error     string    `json:"error"`
	// Failed marca a sincronização que terminou com erro ou nem começou.
	Failed bool `json:"failed"`
}

// Snapshot é o que a tela mostra do módulo.
type Snapshot struct {
	Running     bool             `json:"running"`
	LastRun     *Run             `json:"last_run"`
	Log         []string         `json:"log"`
	Status      *homilies.Status `json:"status"`
	StatusError string           `json:"status_error"`
	NextRun     time.Time        `json:"next_run"`
}

// Deps são as dependências do módulo.
type Deps struct {
	Service *homilies.Service
	Config  *config.Store
	Bus     *events.Bus
	Log     func(string)
	// Ready diz por que ainda não dá para sincronizar (o yt-dlp sendo
	// instalado, por exemplo). O agendador espera até ele devolver nil.
	Ready func() error
	// Notify mostra um aviso do sistema.
	Notify func(title, message string)
	// OpenUI abre a interface numa página (ex.: "/homilies").
	OpenUI func(path string)
	Now    func() time.Time
}

// Module é o módulo de homilias.
type Module struct {
	deps Deps

	mu      sync.Mutex
	running bool
	// mutating marca uma ação que grava no estado em andamento.
	mutating bool
	cancel   context.CancelCauseFunc
	// lifetime é o contexto do app (o de Start): fechar o app interrompe
	// também a sincronização pedida pela tela ou pela bandeja.
	lifetime context.Context
	// retryAt segura o agendador depois de uma sincronização que não começou.
	retryAt     time.Time
	lastRun     *Run
	log         []string
	status      *homilies.Status
	statusError error
	// active conta a sincronização em andamento até ela gravar tudo.
	active sync.WaitGroup
}

// New cria o módulo.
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
	if deps.Ready == nil {
		deps.Ready = func() error { return nil }
	}
	if deps.Notify == nil {
		deps.Notify = func(string, string) {}
	}
	m := &Module{deps: deps, lifetime: context.Background()}
	deps.Service.Log = m.record
	return m
}

// record guarda uma linha do andamento, no log do app e para a tela.
func (m *Module) record(line string) {
	m.deps.Log("homilias: " + line)
	m.mu.Lock()
	running := m.running
	if running {
		m.log = append(m.log, m.deps.Now().Format("15:04:05 ")+line)
		m.log = m.log[max(0, len(m.log)-logLines):]
	}
	m.mu.Unlock()
	if running {
		m.publish()
	}
}

func (m *Module) Name() string  { return "homilies" }
func (m *Module) Title() string { return "Homilias" }

// Start lê a situação e liga o agendador.
func (m *Module) Start(ctx context.Context) {
	m.mu.Lock()
	m.lifetime = ctx
	m.mu.Unlock()
	go m.RefreshStatus()
	scheduler := &schedule.Scheduler{
		// Antes do assistente terminar não há playlist nem pasta definidas.
		Enabled: func() bool {
			cfg := m.deps.Config.Get()
			return cfg.SetupCompleted && cfg.Schedule.Enabled && m.retryDue() && m.deps.Ready() == nil
		},
		Time:    m.dailyTime,
		LastRun: func() time.Time { return m.deps.Config.Get().LastScheduledRun },
		Trigger: func() {
			if err := m.StartSync(ctx, true, nil); err != nil && !errors.Is(err, ErrBusy) {
				m.deps.Log("sincronização agendada não iniciou: " + err.Error())
			}
		},
		Now: m.deps.Now,
	}
	ticker := time.NewTicker(time.Minute)
	go func() {
		defer ticker.Stop()
		scheduler.Run(ctx, ticker.C)
	}()
}

func (m *Module) dailyTime() schedule.DailyTime {
	at, err := schedule.ParseDailyTime(m.deps.Config.Get().Schedule.Time)
	if err != nil {
		return schedule.DailyTime{Hour: 7}
	}
	return at
}

// NextRun é o próximo disparo previsto do agendador.
func (m *Module) NextRun() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.nextRunLocked()
}

// nextRunLocked é o NextRun para quem já segura m.mu.
func (m *Module) nextRunLocked() time.Time {
	next := schedule.NextRun(m.deps.Now(), m.deps.Config.Get().LastScheduledRun, m.dailyTime())
	// Depois de uma sincronização agendada que não começou, o agendador
	// espera até retryAt.
	if m.retryAt.After(next) {
		return m.retryAt
	}
	return next
}

func (m *Module) publish() { m.deps.Bus.Publish(Topic, nil) }

func (m *Module) retryDue() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.deps.Now().Before(m.retryAt)
}

// StartSync inicia uma sincronização em segundo plano. forced lista vídeos
// para baixar mesmo fora da janela de recuperação ("baixar agora").
func (m *Module) StartSync(ctx context.Context, scheduled bool, forced []string) error {
	if err := m.deps.Ready(); err != nil {
		return err
	}
	m.mu.Lock()
	if m.running || m.mutating {
		m.mu.Unlock()
		return ErrBusy
	}
	runCtx, cancel := context.WithCancelCause(ctx)
	// A tela e a bandeja passam um contexto que não acompanha o app.
	stopFollowingApp := context.AfterFunc(m.lifetime, func() { cancel(context.Canceled) })
	m.running, m.cancel = true, cancel
	m.log = nil
	run := &Run{Started: m.deps.Now(), Scheduled: scheduled}
	m.lastRun = run
	m.mu.Unlock()
	m.publish()

	m.active.Add(1)
	go func() {
		defer m.active.Done()
		defer cancel(nil)
		defer stopFollowingApp()
		m.execute(runCtx, run, forced)
	}()
	return nil
}

// Wait espera a sincronização em andamento terminar de gravar. Ao fechar o
// app, cancele o contexto e chame Wait.
func (m *Module) Wait() { m.active.Wait() }

func (m *Module) execute(ctx context.Context, run *Run, forced []string) {
	result, err := m.deps.Service.Sync(ctx, forced)

	m.mu.Lock()
	run.Finished = m.deps.Now()
	// Qualquer sincronização que chegou ao fim conta como a do dia: as falhas
	// de vídeos individuais viram pendências e são retentadas amanhã.
	counts := true
	switch {
	case err == nil:
		run.Error, run.Failed = result.Fatal, result.Fatal != ""
	case errors.Is(err, errCancelledByUser):
		// Também conta, senão o agendador a dispararia de novo no minuto
		// seguinte.
		run.Error = "interrompida"
	case ctx.Err() != nil:
		// Roda de novo quando o app abrir.
		run.Error, counts = "interrompida porque o app fechou", false
	default:
		run.Error, run.Failed, counts = err.Error(), true, false
		// A manual que não começou não deve atrasar o horário marcado.
		if run.Scheduled {
			m.retryAt = run.Finished.Add(startRetry)
		}
	}
	m.running, m.cancel = false, nil
	outcome := run.Error
	m.mu.Unlock()

	if counts {
		if err := m.deps.Config.Update(func(c *config.Config) { c.LastScheduledRun = run.Finished }); err != nil {
			m.deps.Log("gravar a última sincronização: " + err.Error())
		}
	}
	m.deps.Log("sincronização terminou: " + cmp.Or(outcome, "sem erros"))
	m.RefreshStatus()
	if result != nil {
		if title, message, ok := result.Notification(); ok {
			m.deps.Notify(title, message)
		}
	}
}

// CancelSync interrompe a sincronização em andamento.
func (m *Module) CancelSync() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel(errCancelledByUser)
	}
}

// RefreshStatus relê a situação do acervo.
func (m *Module) RefreshStatus() {
	status, err := m.deps.Service.Status()
	m.mu.Lock()
	if err == nil {
		m.status = &status
	}
	m.statusError = err
	m.mu.Unlock()
	m.publish()
}

// Snapshot devolve o estado atual para a tela.
func (m *Module) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot := Snapshot{
		Running: m.running,
		Log:     append([]string(nil), m.log...),
		NextRun: m.nextRunLocked(),
	}
	if m.lastRun != nil {
		run := *m.lastRun
		snapshot.LastRun = &run
	}
	if m.status != nil {
		status := *m.status
		snapshot.Status = &status
	}
	if m.statusError != nil {
		snapshot.StatusError = m.statusError.Error()
	}
	return snapshot
}

// Status resume o módulo para a bandeja.
func (m *Module) Status() modules.Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.running:
		return modules.Status{Health: modules.HealthBusy, Summary: "Sincronizando homilias…"}
	case m.status == nil:
		return modules.Status{Health: modules.HealthWarning, Summary: "Homilias: ainda não configurado"}
	case m.lastRun != nil && m.lastRun.Failed:
		return modules.Status{Health: modules.HealthError, Summary: "Homilias: a última sincronização falhou"}
	}
	status := m.status
	summary := "Homilias: nenhuma na pasta"
	if status.Latest != nil {
		summary = "Última homilia: " + status.Latest.Number
	}
	if status.NeedsAnchor || status.Pending > 0 || len(status.Gaps) > 0 {
		return modules.Status{Health: modules.HealthWarning, Summary: summary + " (ver pendências)"}
	}
	return modules.Status{Health: modules.HealthIdle, Summary: summary}
}

// MenuItems são os itens do módulo no menu da bandeja.
func (m *Module) MenuItems() []tray.Item {
	return []tray.Item{
		{Title: "Sincronizar homilias agora", OnClick: func() {
			if err := m.StartSync(context.Background(), false, nil); err != nil {
				m.deps.Log("sincronizar agora: " + err.Error())
			}
		}},
		{Title: "Abrir pasta das homilias", OnClick: func() {
			snapshot := m.Snapshot()
			if snapshot.Status == nil || snapshot.Status.DestinationDir == "" {
				m.openUI("/homilies/source")
				return
			}
			if err := shell.OpenPath(snapshot.Status.DestinationDir); err != nil {
				m.deps.Log("abrir a pasta das homilias: " + err.Error())
			}
		}},
	}
}

func (m *Module) openUI(path string) {
	if m.deps.OpenUI != nil {
		m.deps.OpenUI(path)
	}
}

// -- consultas e ações --------------------------------------------------------

// mutate roda uma ação que grava no estado, se nenhuma outra nem uma
// sincronização estiver em andamento, e relê a situação depois.
func (m *Module) mutate(action func() error) error {
	m.mu.Lock()
	if m.running || m.mutating {
		m.mu.Unlock()
		return ErrBusy
	}
	m.mutating = true
	m.mu.Unlock()
	err := action()
	m.mu.Lock()
	m.mutating = false
	m.mu.Unlock()
	if err == nil {
		m.RefreshStatus()
	}
	return err
}

// Library devolve a biblioteca completa.
func (m *Module) Library() (homilies.Library, error) { return m.deps.Service.Library() }

// AnchorOptions devolve o maior arquivo e as entradas recentes (usa a rede).
func (m *Module) AnchorOptions(ctx context.Context) (homilies.AnchorOptions, error) {
	return m.deps.Service.AnchorOptions(ctx)
}

// CheckPlaylist confere um link de playlist (usa a rede).
func (m *Module) CheckPlaylist(ctx context.Context, url string) (homilies.PlaylistInfo, error) {
	return m.deps.Service.CheckPlaylist(ctx, url)
}

// SetPlaylist troca a playlist de origem.
func (m *Module) SetPlaylist(url string) (change homilies.PlaylistChange, err error) {
	err = m.mutate(func() (err error) {
		change, err = m.deps.Service.SetPlaylist(url)
		return err
	})
	return change, err
}

// SetDestination define a pasta das homilias.
func (m *Module) SetDestination(path string) error {
	return m.mutate(func() error { return m.deps.Service.SetDestination(path) })
}

// Anchor marca o acervo herdado como resolvido a partir do vídeo escolhido.
func (m *Module) Anchor(ctx context.Context, videoID, file string, before int) (result homilies.AnchorResult, err error) {
	err = m.mutate(func() (err error) {
		result, err = m.deps.Service.AnchorFromPreview(ctx, videoID, file, before)
		return err
	})
	return result, err
}

// Rebuild refaz o registro lendo os metadados dos arquivos.
func (m *Module) Rebuild(ctx context.Context) (recovered int, err error) {
	err = m.mutate(func() (err error) {
		recovered, err = m.deps.Service.Rebuild(ctx)
		return err
	})
	return recovered, err
}

// Retry zera as tentativas de um vídeo.
func (m *Module) Retry(videoID string) error {
	return m.mutate(func() error { return m.deps.Service.Retry(videoID) })
}

// Ignore faz o app nunca baixar o vídeo.
func (m *Module) Ignore(videoID string) error {
	return m.mutate(func() error { return m.deps.Service.Ignore(videoID) })
}

// Unignore volta a considerar o vídeo.
func (m *Module) Unignore(videoID string) error {
	return m.mutate(func() error { return m.deps.Service.Unignore(videoID) })
}

// SetManualNumber fixa (ou, com number vazio, remove) o número de um vídeo.
func (m *Module) SetManualNumber(videoID, number string) error {
	return m.mutate(func() error { return m.deps.Service.SetManualNumber(videoID, number) })
}
