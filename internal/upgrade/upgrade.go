// Package upgrade junta as peças de atualização num ciclo: de tempos em tempos
// consulta as versões publicadas, instala o yt-dlp novo e prepara a troca do
// próprio executável.
//
// O yt-dlp novo fica ao lado do anterior e vale para as próximas execuções,
// sem esperar as que estão rodando. O executável do app é baixado para .new, e
// a troca acontece ao reiniciar (ver Restart), com volta automática se a
// versão nova não subir.
package upgrade

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/iagonca/Acervo/internal/components"
	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/events"
	"github.com/iagonca/Acervo/internal/install"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/update"
)

// Repositório de onde vêm as versões do app.
const (
	Owner = "iagonca"
	Repo  = "Acervo"
)

// Nomes das partes atualizáveis, como aparecem na tela.
const (
	appName   = "Acervo"
	ytdlpName = "yt-dlp"
)

// Topic é o tópico dos eventos de atualização.
const Topic = "updates"

const (
	// CheckInterval é o intervalo entre as verificações automáticas, contado a
	// partir da última que deu certo. Para procurar antes disso, há o botão
	// "Procurar agora".
	CheckInterval = 7 * 24 * time.Hour
	// RetryInterval é a espera depois de uma verificação que falhou (sem
	// internet, por exemplo), para não ficar uma semana sem tentar.
	RetryInterval = time.Hour
	// missingRetryInterval é a espera quando falta o yt-dlp, o Deno ou o
	// ffmpeg, sem os quais nada funciona.
	missingRetryInterval = 5 * time.Minute
	// ytdlpMinAge é quanto uma versão do yt-dlp espera depois de publicada. Só
	// não vale quando a que está em uso para de funcionar.
	ytdlpMinAge = 3 * 24 * time.Hour
	// ytdlpMaxFailures é quantas falhas seguidas, sem nenhum download bom no
	// meio, contam como "parou de funcionar". Uma só pode ser do vídeo ou da
	// rede.
	ytdlpMaxFailures = 3
)

// Component é a situação de uma parte atualizável.
type Component struct {
	Name      string `json:"name"`
	Installed string `json:"installed"`
	Latest    string `json:"latest"`
}

// Snapshot é o que a tela de atualizações mostra.
type Snapshot struct {
	Checking       bool        `json:"checking"`
	LastCheck      time.Time   `json:"last_check"`
	Error          string      `json:"error,omitempty"`
	Components     []Component `json:"components"`
	PendingRestart string      `json:"pending_restart,omitempty"`
	Disabled       bool        `json:"disabled"`
}

// Deps são as dependências do gerenciador.
type Deps struct {
	Layout paths.Layout
	Config *config.Store
	Bus    *events.Bus
	Log    func(string)
	// Version é a versão deste executável ("dev" em desenvolvimento).
	Version string
	// App consulta as releases do Acervo.
	App *update.Client
	// AppKey confere a assinatura das versões do Acervo.
	AppKey ed25519.PublicKey
	YtDlp  install.YtDlp
	// Tools são os programas de versão fixa, baixados com HTTP.
	Tools []install.Tool
	HTTP  *http.Client
}

// Manager é o gerenciador de atualizações.
type Manager struct {
	deps Deps

	mu       sync.Mutex
	snapshot Snapshot
	// checking deixa uma operação de atualização por vez: a verificação
	// periódica e o assistente usariam a mesma pasta de instalação.
	checking sync.Mutex
	// rejected guarda, por parte, a versão que não passou no teste, para ela
	// não ser baixada de novo a cada hora. Fica só em memória: abrir o app de
	// novo tenta outra vez.
	rejected map[string]string
	// ytdlpFailures conta as falhas desde o último download que deu certo.
	ytdlpFailures int
	// rescuedAt é a última vez que uma falha do yt-dlp antecipou a versão nova.
	rescuedAt time.Time
}

// New cria o gerenciador.
func New(deps Deps) *Manager {
	if deps.Log == nil {
		deps.Log = func(string) {}
	}
	if deps.Bus == nil {
		deps.Bus = &events.Bus{}
	}
	m := &Manager{deps: deps, rejected: map[string]string{}}
	// Em desenvolvimento o executável não é o instalado: não há o que
	// atualizar.
	m.snapshot.Disabled = deps.Version == "dev"
	// Uma versão baixada antes de o PC reiniciar continua à espera da troca.
	if !m.snapshot.Disabled {
		m.snapshot.PendingRestart = m.selfUpdate().Pending()
	}
	return m
}

// Snapshot devolve a última situação conhecida.
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	snapshot := m.snapshot
	snapshot.Components = slices.Clone(m.snapshot.Components)
	return snapshot
}

func (m *Manager) set(change func(*Snapshot)) {
	m.mu.Lock()
	change(&m.snapshot)
	m.mu.Unlock()
	m.deps.Bus.Publish(Topic, nil)
}

// Run faz as verificações automáticas: a primeira quando já passou
// CheckInterval desde a última bem-sucedida (gravada no config, porque o app
// reinicia com o Windows), nunca antes de minDelay depois de abrir. Se
// faltar um programa, como logo depois de vir da versão em Python, a primeira é
// imediata.
func (m *Manager) Run(ctx context.Context, minDelay time.Duration) {
	if m.Snapshot().Disabled {
		return
	}
	cfg := m.deps.Config.Get()
	delay := NextCheckDelay(cfg.UpdateCheckedAt, time.Now(), minDelay)
	// Durante o assistente, quem instala é o botão da tela.
	if cfg.SetupCompleted && m.incomplete() {
		delay = 0
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		delay = CheckInterval
		if err := m.CheckAndApply(ctx); err != nil {
			m.deps.Log("atualização: " + err.Error())
			delay = RetryInterval
			// A que não passou no teste não merece ser baixada a cada 5 minutos.
			if m.incomplete() && !errors.Is(err, install.ErrCheckFailed) {
				delay = missingRetryInterval
			}
		}
		timer.Reset(delay)
	}
}

// NextCheckDelay diz quanto falta para a próxima verificação automática.
func NextCheckDelay(lastSuccess, now time.Time, minDelay time.Duration) time.Duration {
	return max(lastSuccess.Add(CheckInterval).Sub(now), minDelay)
}

// CheckAndApply consulta as versões publicadas e instala o que houver de novo.
func (m *Manager) CheckAndApply(ctx context.Context) error {
	if m.Snapshot().Disabled || !m.checking.TryLock() {
		return nil
	}
	defer m.checking.Unlock()
	m.set(func(s *Snapshot) { s.Checking = true })

	latestYtDlp, ytdlpErr := m.checkYtDlp(ctx, ytdlpMinAge)
	toolsErr := m.checkTools(ctx)
	latestApp, appErr := m.checkApp(ctx)
	var failures []error
	if ytdlpErr != nil {
		failures = append(failures, fmt.Errorf("%s: %w", ytdlpName, ytdlpErr))
	}
	if appErr != nil {
		failures = append(failures, fmt.Errorf("%s: %w", appName, appErr))
	}
	err := errors.Join(append(failures, toolsErr)...)

	now := time.Now()
	m.set(func(s *Snapshot) {
		s.Checking, s.LastCheck, s.Error = false, now, ""
		if err != nil {
			s.Error = err.Error()
		}
		s.Components = []Component{
			{Name: appName, Installed: m.deps.Version, Latest: latestApp},
			{Name: ytdlpName, Installed: m.YtDlpVersion(), Latest: latestYtDlp},
		}
		for _, tool := range m.deps.Tools {
			component := Component{Name: tool.Name, Latest: tool.Version}
			if tool.Installed(m.deps.Layout.ToolsDir()) {
				component.Installed = tool.Version
			}
			s.Components = append(s.Components, component)
		}
	})
	// Só a verificação que deu certo conta para o intervalo de CheckInterval.
	if err != nil {
		return err
	}
	if err := m.deps.Config.Update(func(c *config.Config) { c.UpdateCheckedAt = now }); err != nil {
		m.deps.Log("gravar a data da verificação: " + err.Error())
	}
	return nil
}

func (m *Manager) wasRejected(name, version string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.rejected[name] == version
}

func (m *Manager) reject(name, version string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rejected[name] = version
}

// -- yt-dlp ------------------------------------------------------------------

// YtDlpVersion devolve a versão do yt-dlp em uso, ou vazio se ele faltar.
func (m *Manager) YtDlpVersion() string {
	version, _ := m.deps.YtDlp.Current()
	return version
}

// checkYtDlp instala a versão mais nova publicada há pelo menos minAge e a
// devolve.
func (m *Manager) checkYtDlp(ctx context.Context, minAge time.Duration) (string, error) {
	release, err := m.deps.YtDlp.Latest(ctx, minAge)
	if err != nil {
		return "", err
	}
	version := release.TagName
	// Sem nenhuma versão instalada, vale tentar de novo a recusada: o teste pode
	// ter falhado por causa do antivírus.
	rejected := m.wasRejected(ytdlpName, version) && m.YtDlpVersion() != ""
	if !m.deps.YtDlp.IsNewer(release) || rejected {
		return version, nil
	}
	err = m.deps.YtDlp.Install(ctx, release, nil)
	switch {
	case errors.Is(err, install.ErrCheckFailed):
		m.reject(ytdlpName, version)
	case err == nil:
		m.deps.Log("yt-dlp atualizado para " + version)
	}
	return version, err
}

// YtDlpFailed é chamado quando uma falha sugere que o yt-dlp em uso ficou
// velho. Depois de ytdlpMaxFailures seguidas, instala a versão mais nova sem a
// espera de ytdlpMinAge, no máximo uma vez por hora.
func (m *Manager) YtDlpFailed(ctx context.Context) {
	m.mu.Lock()
	m.ytdlpFailures++
	broken := m.ytdlpFailures >= ytdlpMaxFailures
	m.mu.Unlock()
	if !broken || m.Snapshot().Disabled || !m.checking.TryLock() {
		return
	}
	defer m.checking.Unlock()
	if time.Since(m.rescuedAt) < RetryInterval {
		return
	}
	m.rescuedAt = time.Now()
	if _, err := m.checkYtDlp(ctx, 0); err != nil {
		m.deps.Log("procurar um yt-dlp mais novo depois de uma falha: " + err.Error())
	}
}

// YtDlpWorked é chamado a cada download que deu certo.
func (m *Manager) YtDlpWorked() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ytdlpFailures = 0
}

// InstallYtDlp instala a versão mais recente, para o assistente da primeira
// execução.
func (m *Manager) InstallYtDlp(ctx context.Context, progress components.ProgressFunc) error {
	m.checking.Lock()
	defer m.checking.Unlock()
	// Uma verificação periódica pode ter acabado de instalar.
	if m.YtDlpVersion() != "" {
		return nil
	}
	release, err := m.deps.YtDlp.Latest(ctx, ytdlpMinAge)
	if err != nil {
		return err
	}
	return m.deps.YtDlp.Install(ctx, release, progress)
}

// -- Deno e ffmpeg -----------------------------------------------------------

// incomplete diz se falta algum dos programas.
func (m *Manager) incomplete() bool {
	return m.YtDlpVersion() == "" || slices.ContainsFunc(m.deps.Tools, func(tool install.Tool) bool {
		return !tool.Installed(m.deps.Layout.ToolsDir())
	})
}

func (m *Manager) checkTools(ctx context.Context) error {
	var failures []error
	for _, tool := range m.deps.Tools {
		failures = append(failures, m.installTool(ctx, tool, nil))
	}
	return errors.Join(failures...)
}

// InstallTool instala uma ferramenta, para o assistente da primeira execução.
func (m *Manager) InstallTool(ctx context.Context, tool install.Tool, progress components.ProgressFunc) error {
	m.checking.Lock()
	defer m.checking.Unlock()
	return m.installTool(ctx, tool, progress)
}

func (m *Manager) installTool(ctx context.Context, tool install.Tool, progress components.ProgressFunc) error {
	root := m.deps.Layout.ToolsDir()
	if !tool.Installed(root) {
		if err := tool.Install(ctx, m.deps.HTTP, root, progress); err != nil {
			return err
		}
	}
	tool.RemoveOthers(root)
	return nil
}

// -- executável ------------------------------------------------------------

func (m *Manager) selfUpdate() update.SelfUpdate {
	return update.SelfUpdate{ExePath: m.deps.Layout.Executable(), Version: m.deps.Version, Key: m.deps.AppKey}
}

// checkApp baixa a versão publicada do app, se for mais nova, e a devolve. Sem
// nenhuma publicada, devolve vazio.
func (m *Manager) checkApp(ctx context.Context) (string, error) {
	release, err := m.deps.App.Latest(ctx)
	if errors.Is(err, update.ErrNoRelease) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	parsed, err := update.ParseVersion(release.TagName)
	if err != nil {
		return "", err
	}
	version := parsed.String()
	current, err := update.ParseVersion(m.deps.Version)
	if err != nil {
		return version, err
	}
	if !parsed.Newer(current) || m.wasRejected(appName, version) || m.Snapshot().PendingRestart == version {
		return version, nil
	}
	if err := m.deps.App.FetchUpdate(ctx, release, version, m.selfUpdate()); err != nil {
		// O arquivo recusado pode ter tomado o lugar de um que esperava a troca.
		m.set(func(s *Snapshot) { s.PendingRestart = m.selfUpdate().Pending() })
		return version, err
	}
	m.deps.Log("Acervo " + version + " baixado; entra ao reiniciar")
	m.set(func(s *Snapshot) { s.PendingRestart = version })
	return version, nil
}

// HealthTimeout é quanto a versão antiga espera o sinal da nova.
const HealthTimeout = 20 * time.Second

// Restart troca o executável pela versão baixada e abre a nova com
// afterUpdateFlag. Se a nova não der sinal em HealthTimeout, ela é
// encerrada, a troca é desfeita e o erro volta: o app atual segue rodando.
// Com sucesso, quem chama deve liberar a instância e sair.
func (m *Manager) Restart(ctx context.Context, afterUpdateFlag string) error {
	// Um download terminando entre a conferência e a troca poria no lugar um
	// arquivo ainda não conferido.
	if !m.checking.TryLock() {
		return errors.New("há uma verificação de atualizações em andamento; tente de novo daqui a pouco")
	}
	defer m.checking.Unlock()
	self := m.selfUpdate()
	if err := self.Swap(); err != nil {
		// Um arquivo recusado foi apagado, e a próxima verificação baixa outro.
		m.set(func(s *Snapshot) { s.PendingRestart = self.Pending() })
		return err
	}
	command := exec.Command(self.ExePath, afterUpdateFlag)
	if err := command.Start(); err != nil {
		if revertErr := self.Revert(); revertErr != nil {
			return fmt.Errorf("abrir a versão nova: %w; e voltar para a anterior falhou: %v", err, revertErr)
		}
		// O Revert apagou o arquivo novo: a próxima verificação baixa de novo.
		m.set(func(s *Snapshot) { s.PendingRestart = "" })
		return fmt.Errorf("abrir a versão nova: %w", err)
	}
	healthy := self.WaitHealthy(ctx, HealthTimeout, 250*time.Millisecond)
	// Com o app fechando durante a espera, a falha não diz nada sobre a versão.
	closing := ctx.Err() != nil
	if !healthy {
		command.Process.Kill()
		command.Wait()
		if err := self.Revert(); err != nil {
			return fmt.Errorf("a versão nova não subiu, e voltar para a anterior falhou: %w", err)
		}
		// Sem isso, a próxima verificação baixaria a mesma versão de novo.
		m.set(func(s *Snapshot) {
			if !closing {
				m.rejected[appName] = s.PendingRestart
			}
			s.PendingRestart = ""
		})
		return errors.New("a versão nova não subiu; o app continua na versão atual")
	}
	go command.Wait()
	return nil
}

// ConfirmHealthy é chamado pela versão nova ao subir: dá o sinal para a
// antiga e limpa os restos da troca.
func (m *Manager) ConfirmHealthy() error {
	self := m.selfUpdate()
	if err := self.MarkHealthy(); err != nil {
		return err
	}
	// A antiga ainda está saindo; o .old só pode ser apagado depois.
	go func() {
		time.Sleep(5 * time.Second)
		self.Cleanup()
	}()
	return nil
}
