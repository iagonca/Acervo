package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/iagonca/Acervo/internal/components"
	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/dialog"
	"github.com/iagonca/Acervo/internal/events"
	"github.com/iagonca/Acervo/internal/homilies"
	"github.com/iagonca/Acervo/internal/install"
	"github.com/iagonca/Acervo/internal/instance"
	"github.com/iagonca/Acervo/internal/migrate"
	"github.com/iagonca/Acervo/internal/modules"
	"github.com/iagonca/Acervo/internal/modules/downloader"
	homiliesmodule "github.com/iagonca/Acervo/internal/modules/homilies"
	"github.com/iagonca/Acervo/internal/paths"
	"github.com/iagonca/Acervo/internal/process"
	"github.com/iagonca/Acervo/internal/shell"
	"github.com/iagonca/Acervo/internal/signing"
	"github.com/iagonca/Acervo/internal/tray"
	"github.com/iagonca/Acervo/internal/ui"
	"github.com/iagonca/Acervo/internal/update"
	"github.com/iagonca/Acervo/internal/upgrade"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// AfterUpdateFlag é passado à versão nova ao reiniciar depois de uma
// atualização: ela confirma que subiu antes de qualquer outra coisa.
const AfterUpdateFlag = "--after-update"

// instanceName é o nome do mutex do Windows. O prefixo "Local\" (por
// sessão) é posto por instance.Acquire; repeti-lo aqui daria um nome com
// barra invertida, que o Windows não aceita.
const instanceName = "Acervo"

// lockRetry é quanto a versão nova espera a antiga soltar a trava.
const lockRetry = 30 * time.Second

// firstUpdateDelay deixa o app abrir antes da primeira consulta às releases.
const firstUpdateDelay = time.Minute

// Options vêm da linha de comando.
type Options struct {
	Version     string
	Autostart   bool
	AfterUpdate bool
}

// Run executa o app até a pessoa escolher Sair na bandeja.
func Run(opts Options) error {
	layout, err := paths.Default()
	if err != nil {
		return err
	}
	logger, err := OpenLog(layout.LogFile())
	if err != nil {
		return err
	}
	defer logger.Close()
	log := logger.Log
	log(fmt.Sprintf("Acervo %s iniciando (%s)", opts.Version, layout.Root))
	if err := start(layout, opts, log); err != nil {
		log("o app não abriu: " + err.Error())
		// Sem janela de console, o aviso é o único jeito de a pessoa saber.
		if notifyErr := shell.Notify("O Acervo não abriu", err.Error()); notifyErr != nil {
			log("mostrar o aviso: " + notifyErr.Error())
		}
		return err
	}
	return nil
}

func start(layout paths.Layout, opts Options, log func(string)) error {
	// A versão antiga espera este sinal para sair; ele vem antes da trava,
	// que ela só solta depois de recebê-lo. Antes do sinal, a versão nova
	// monta o app uma vez e descarta: se isso falhar, ela sai sem o sinal e
	// a antiga desfaz a troca.
	if opts.AfterUpdate {
		if err := checkStartup(layout, opts, log); err != nil {
			return fmt.Errorf("montar a versão nova: %w", err)
		}
		if err := upgrade.New(upgrade.Deps{Layout: layout, Version: opts.Version}).ConfirmHealthy(); err != nil {
			log("confirmar a atualização: " + err.Error())
		}
	}

	if installed, err := selfInstall(layout, opts, log); err != nil || installed {
		return err
	}

	lock, err := acquireInstance(layout, opts.AfterUpdate)
	if errors.Is(err, instance.ErrAlreadyRunning) {
		openExisting(layout, log)
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Release()

	// Vem antes de montar o app, que já pode gravar.
	if err := backup(layout); err != nil {
		return fmt.Errorf("guardar a cópia de segurança dos dados: %w", err)
	}
	a, err := build(layout, opts, log)
	if err != nil {
		return err
	}
	return a.run(opts)
}

// backup guarda uma cópia dos dados na primeira vez que esta versão abre.
func backup(layout paths.Layout) error {
	library, err := newLibrary(layout, nil)
	if err != nil {
		return err
	}
	return migrate.Backup(layout.BackupDir(), append(library.Files(), layout.ConfigFile(),
		layout.DownloaderHistory(), layout.DownloaderPresets(), layout.DownloaderArchive()))
}

func newLibrary(layout paths.Layout, youtube homilies.YouTube) (*homilies.Service, error) {
	dataDir, err := homilies.DefaultDataDir()
	if err != nil {
		return nil, err
	}
	return homilies.New(youtube, layout.HomiliesConfig(), dataDir), nil
}

// selfInstall copia o executável para a pasta do app quando ele foi aberto
// de outro lugar (a pasta Downloads, por exemplo), liga o início automático,
// cria o atalho e abre a cópia instalada. Devolve true se a cópia assumiu.
// Em desenvolvimento e fora do Windows não faz nada.
func selfInstall(layout paths.Layout, opts Options, log func(string)) (bool, error) {
	if opts.Version == "dev" || runtime.GOOS != "windows" {
		return false, nil
	}
	running, err := os.Executable()
	if err != nil {
		return false, err
	}
	target := layout.Executable()
	if !install.NeedsSelfInstall(running, target) {
		return false, nil
	}
	// Com o app já aberto, o executável instalado está em uso e não dá para
	// trocá-lo.
	if lock, err := instance.Acquire(instanceName, lockFile(layout)); errors.Is(err, instance.ErrAlreadyRunning) {
		openExisting(layout, log)
		if err := shell.Notify("O Acervo já está aberto", "Para instalar esta versão, clique com o botão direito "+
			"no ícone perto do relógio, escolha Sair e abra este arquivo de novo."); err != nil {
			log("mostrar o aviso: " + err.Error())
		}
		return true, nil
	} else if err == nil {
		lock.Release()
	}
	if err := install.CopySelf(running, target); err != nil {
		return false, fmt.Errorf("copiar o app para %s: %w", target, err)
	}
	if err := install.EnableAutostart(target); err != nil {
		log("início automático: " + err.Error())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := install.CreateShortcut(ctx, target); err != nil {
		log("atalho do Menu Iniciar: " + err.Error())
	}
	log("app instalado em " + target)
	return true, exec.Command(target).Start()
}

// checkStartup monta o app sem ligar nada e descarta. A montagem de verdade
// vem depois da trava, porque a configuração lida aqui ainda pode mudar
// enquanto a versão antiga sai.
func checkStartup(layout paths.Layout, opts Options, log func(string)) error {
	a, err := build(layout, opts, log)
	if err != nil {
		return err
	}
	a.cancel()
	return a.server.Close()
}

func lockFile(layout paths.Layout) string { return filepath.Join(layout.Root, "instance.lock") }

func acquireInstance(layout paths.Layout, wait bool) (*instance.Lock, error) {
	deadline := time.Now().Add(lockRetry)
	for {
		lock, err := instance.Acquire(instanceName, lockFile(layout))
		if !errors.Is(err, instance.ErrAlreadyRunning) || !wait || time.Now().After(deadline) {
			return lock, err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// openExisting abre no navegador a interface da instância que já roda.
func openExisting(layout paths.Layout, log func(string)) {
	info, err := instance.Read(layout.InstanceFile())
	if err != nil || info.URL == "" {
		log("o Acervo já está aberto, mas o endereço dele não foi encontrado")
		return
	}
	if err := shell.OpenURL(info.URL); err != nil {
		log("abrir o navegador: " + err.Error())
	}
}

type desktopApp struct {
	layout     paths.Layout
	log        func(string)
	config     *config.Store
	bus        *events.Bus
	server     *ui.Server
	homilies   *homiliesmodule.Module
	downloader *downloader.Module
	upgrade    *upgrade.Manager
	// dataErr é o que não deu para ler dos dados ao abrir.
	dataErr error

	ctx    context.Context
	cancel context.CancelFunc

	mu           sync.Mutex
	removeOnExit bool
}

// newYtDlp é a instalação do yt-dlp oficial na pasta do app.
func newYtDlp(layout paths.Layout, runner process.Runner) install.YtDlp {
	return install.YtDlp{
		Dir:      layout.YtDlpDir(),
		Releases: update.NewClient("yt-dlp", "yt-dlp"),
		Verify:   install.VerifyYtDlpSignature,
		Check: func(ctx context.Context, program string) (string, error) {
			// A primeira execução é demorada: o antivírus lê o arquivo inteiro.
			ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
			defer cancel()
			tools := func() (ytdlp.Tools, error) { return ytdlp.Tools{Program: program}, nil }
			return ytdlp.Client{Runner: runner, Tools: tools}.Version(ctx)
		},
	}
}

var errNoTools = errors.New("faltam programas que o app baixa sozinho; veja em Configurações → Atualizações")

// findTools localiza o yt-dlp e o que ele usa. Fora do Windows (desenvolvimento)
// tudo vem do sistema.
func findTools(layout paths.Layout, installed install.YtDlp) (ytdlp.Tools, error) {
	if runtime.GOOS != "windows" {
		program, err := exec.LookPath("yt-dlp")
		return ytdlp.Tools{Program: program}, err
	}
	_, program := installed.Current()
	if program == "" {
		return ytdlp.Tools{}, errNoTools
	}
	tools := ytdlp.Tools{Program: program, FFmpegDir: install.FFmpeg.Locate(layout.ToolsDir())}
	if dir := install.Deno.Locate(layout.ToolsDir()); dir != "" {
		tools.Deno = filepath.Join(dir, "deno.exe")
	}
	if tools.Deno == "" || tools.FFmpegDir == "" {
		return ytdlp.Tools{}, errNoTools
	}
	return tools, nil
}

func build(layout paths.Layout, opts Options, log func(string)) (*desktopApp, error) {
	store, configErr := config.Open(layout.ConfigFile())
	if store == nil {
		return nil, configErr
	}
	bus := &events.Bus{}
	runner := process.ExecRunner{}
	installed := newYtDlp(layout, runner)
	ctx, cancel := context.WithCancel(context.Background())
	a := &desktopApp{layout: layout, log: log, config: store, bus: bus, ctx: ctx, cancel: cancel}
	youtube := ytdlp.Client{
		Runner:       runner,
		Tools:        func() (ytdlp.Tools, error) { return findTools(layout, installed) },
		OnOutdated:   func() { go a.upgrade.YtDlpFailed(ctx) },
		OnDownloaded: func() { a.upgrade.YtDlpWorked() },
	}
	library, err := newLibrary(layout, youtube)
	if err != nil {
		return nil, err
	}
	library.ReadVideoID = homilies.ReadVideoID(runner, func() string {
		// Sem o ffmpeg do app, vale o do sistema.
		return filepath.Join(install.FFmpeg.Locate(layout.ToolsDir()), "ffprobe")
	})
	server, err := ui.NewServer(bus, log)
	if err != nil {
		return nil, err
	}
	a.server = server
	// Conferido antes de o app gravar qualquer coisa por cima.
	a.dataErr = errors.Join(configErr, library.Check(), downloader.Check(layout))
	openUI := func(path string) { a.open(path) }

	a.homilies = homiliesmodule.New(homiliesmodule.Deps{
		Service: library, Config: store, Bus: bus, Log: log, OpenUI: openUI,
		Ready: func() error {
			_, err := findTools(layout, installed)
			return err
		},
		Notify: func(title, message string) {
			go func() {
				if err := shell.Notify(title, message); err != nil {
					log("mostrar o aviso: " + err.Error())
				}
			}()
		},
	})
	a.downloader = downloader.New(downloader.Deps{YtDlp: youtube, Layout: layout, Config: store, Bus: bus, Log: log, OpenUI: openUI})
	a.upgrade = upgrade.New(upgrade.Deps{
		Layout: layout, Config: store, Bus: bus, Log: log, Version: opts.Version,
		App: update.NewClient(upgrade.Owner, upgrade.Repo), AppKey: signing.PublicKey(), YtDlp: installed,
		Tools: []install.Tool{install.Deno, install.FFmpeg}, HTTP: components.NewHTTPClient(30 * time.Minute),
	})

	installer := &Installer{
		Layout: layout, Components: a.upgrade, Bus: bus, Log: log,
		Finished: func() { a.homilies.RefreshStatus() },
	}

	_, err = ui.Register(ui.Deps{
		Server: server, Homilies: a.homilies, Downloader: a.downloader, Upgrade: a.upgrade,
		Config: store, Setup: installer, Version: opts.Version, Log: log,
		Problem:    a.dataProblem(),
		PickFolder: dialog.PickFolder,
		OpenPath:   shell.OpenPath,
		Reveal:     shell.Reveal,
		Restart:    a.restart,
		Uninstall:  func() error { return a.uninstall(opts.Version == "dev") },
	})
	if err != nil {
		cancel()
		return nil, err
	}
	return a, nil
}

// dataProblem explica na tela o que não deu para ler, ou devolve vazio.
func (a *desktopApp) dataProblem() string {
	if a.dataErr == nil {
		return ""
	}
	return fmt.Sprintf("Alguns arquivos do Acervo não puderam ser lidos: %s. Nada da versão anterior foi apagado, "+
		"e a cópia feita na primeira abertura está em %s.",
		strings.ReplaceAll(a.dataErr.Error(), "\n", "; "), a.layout.BackupDir())
}

// removeObsolete apaga o que a versão em Python deixou, se tudo foi lido.
func (a *desktopApp) removeObsolete() {
	if a.dataErr != nil {
		a.log("dados ilegíveis, nada foi apagado: " + a.dataErr.Error())
		return
	}
	if err := migrate.RemoveObsolete(a.layout); err != nil {
		// Volta a tentar na próxima abertura.
		a.log("apagar os arquivos da versão anterior: " + err.Error())
	}
}

func (a *desktopApp) open(path string) {
	if err := shell.OpenURL(a.server.URL(path)); err != nil {
		a.log("abrir o navegador: " + err.Error())
	}
}

func (a *desktopApp) run(opts Options) error {
	if err := instance.Publish(a.layout.InstanceFile(), instance.Info{PID: os.Getpid(), URL: a.server.URL("/")}); err != nil {
		a.log("publicar o endereço da interface: " + err.Error())
	}
	go func() {
		if err := a.server.Serve(a.ctx); err != nil {
			a.log("servidor da interface: " + err.Error())
		}
	}()
	a.homilies.Start(a.ctx)
	a.downloader.Start(a.ctx)
	go a.upgrade.Run(a.ctx, firstUpdateDelay)
	go a.removeObsolete()

	// No login o app fica quieto na bandeja; aberto à mão, mostra a
	// interface. Sem a configuração inicial, mostra sempre.
	if !opts.Autostart || !a.config.Get().SetupCompleted {
		a.open("/")
	}

	tray.Run(a.menu(), func() { a.open("/") }, a.watchState, a.shutdown)
	return nil
}

func (a *desktopApp) menu() []tray.Item {
	items := []tray.Item{{Title: "Abrir o Acervo", OnClick: func() { a.open("/") }}, {Separator: true}}
	items = append(items, a.homilies.MenuItems()...)
	items = append(items, a.downloader.MenuItems()...)
	return append(items,
		tray.Item{Separator: true},
		tray.Item{Title: "Procurar atualizações", OnClick: func() {
			go a.upgrade.CheckAndApply(a.ctx)
			a.open("/settings")
		}},
		tray.Item{Title: "Sair", OnClick: tray.Quit},
	)
}

// watchState atualiza o ícone logo depois de uma rajada de eventos (juntada
// em trayBatch, como no SSE) e, sem eventos, a cada minuto.
const trayBatch = 300 * time.Millisecond

func (a *desktopApp) watchState(t *tray.Tray) {
	events, unsubscribe := a.bus.Subscribe()
	ticker := time.NewTicker(time.Minute)
	refresh := func() {
		status := modules.Combine(a.homilies.Status(), a.downloader.Status(), a.updatesStatus())
		tooltip := "Acervo"
		if status.Summary != "" {
			tooltip += " · " + status.Summary
		}
		t.SetState(status.Health.TrayState(), tooltip)
	}
	refresh()
	go func() {
		defer ticker.Stop()
		defer unsubscribe()
		// pending é nil (bloqueia para sempre) até chegar um evento.
		var pending <-chan time.Time
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-events:
				if pending == nil {
					pending = time.After(trayBatch)
				}
				continue
			case <-pending:
				pending = nil
			case <-ticker.C:
			}
			refresh()
		}
	}()
}

func (a *desktopApp) updatesStatus() modules.Status {
	if pending := a.upgrade.Snapshot().PendingRestart; pending != "" {
		return modules.Status{Summary: "Versão " + pending + " pronta; reinicie"}
	}
	return modules.Status{}
}

// restart troca pela versão baixada. Com sucesso, a nova já está no ar e
// esta sai, soltando a trava que a nova espera.
func (a *desktopApp) restart() error {
	if err := a.upgrade.Restart(a.ctx, AfterUpdateFlag); err != nil {
		return err
	}
	quitAfter(500 * time.Millisecond)
	return nil
}

// quitAfter fecha a bandeja depois de delay, dando tempo para a interface
// responder ao pedido que provocou a saída.
func quitAfter(delay time.Duration) {
	go func() {
		time.Sleep(delay)
		tray.Quit()
	}()
}

// uninstall desfaz o que a instalação fez. A pasta do app é apagada depois
// que ele sai; em desenvolvimento ela fica, por segurança.
func (a *desktopApp) uninstall(dev bool) error {
	if err := install.DisableAutostart(); err != nil {
		return fmt.Errorf("remover o início automático: %w", err)
	}
	if err := install.RemoveShortcut(); err != nil {
		a.log("remover o atalho: " + err.Error())
	}
	a.mu.Lock()
	a.removeOnExit = !dev
	a.mu.Unlock()
	a.log("desinstalação pedida")
	quitAfter(time.Second)
	return nil
}

// shutdown roda quando a bandeja fecha: para as tarefas e espera os
// processos em andamento terminarem de gravar.
func (a *desktopApp) shutdown() {
	a.log("encerrando")
	a.cancel()
	a.homilies.Wait()
	a.downloader.Wait()
	a.mu.Lock()
	remove := a.removeOnExit
	a.mu.Unlock()
	if remove {
		if err := install.ScheduleRemoval(a.layout.Root); err != nil {
			a.log("apagar a pasta do app: " + err.Error())
		}
	}
}
