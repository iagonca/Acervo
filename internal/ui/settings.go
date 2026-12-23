package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/iagonca/Acervo/internal/config"
	"github.com/iagonca/Acervo/internal/modules/downloader"
	"github.com/iagonca/Acervo/internal/schedule"
	"github.com/iagonca/Acervo/internal/upgrade"
)

func (a *App) settingsRoutes() {
	s := a.Server
	s.Handle("GET /settings", a.setupGate(a.settingsPage))
	s.Handle("POST /settings/schedule", a.saveSchedule)
	s.Handle("POST /settings/downloader", a.saveDownloaderSettings)
	s.Handle("POST /settings/uninstall", a.uninstall)
	s.Handle("GET /partials/updates", a.updatesPartial)
	s.Handle("POST /updates/check", a.checkUpdates)
	s.Handle("POST /updates/restart", a.restart)
}

// maxConcurrency acompanha o limite que config.Normalize aplica.
const maxConcurrency = 5

type settingsData struct {
	Config             config.Config
	ConcurrencyChoices []int
	Updates            upgrade.Snapshot
	NextRun            time.Time
}

func (a *App) settingsPage(w http.ResponseWriter, r *http.Request) {
	choices := make([]int, maxConcurrency)
	for i := range choices {
		choices[i] = i + 1
	}
	a.page(w, "settings", "Configurações", "settings", settingsData{
		Config:             a.Config.Get(),
		ConcurrencyChoices: choices,
		Updates:            a.Upgrade.Snapshot(),
		NextRun:            a.Homilies.NextRun(),
	})
}

// saveScheduleForm valida e grava o horário do formulário, junto com o que
// extra mudar na mesma gravação.
func (a *App) saveScheduleForm(r *http.Request, extra func(*config.Config)) (enabled bool, err error) {
	at, err := schedule.ParseDailyTime(formValue(r, "time"))
	if err != nil {
		return false, err
	}
	enabled = r.FormValue("enabled") == "on"
	return enabled, a.Config.Update(func(c *config.Config) {
		c.Schedule.Enabled, c.Schedule.Time = enabled, at.String()
		if extra != nil {
			extra(c)
		}
	})
}

func (a *App) saveSchedule(w http.ResponseWriter, r *http.Request) {
	enabled, err := a.saveScheduleForm(r, nil)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if next := formValue(r, "next"); next != "" {
		redirect(w, r, next)
		return
	}
	if !enabled {
		a.notice(w, "Sincronização automática desligada.")
		return
	}
	a.notice(w, "Horário salvo. Próxima sincronização: "+formatDateTime(a.Homilies.NextRun())+".")
}

func (a *App) saveDownloaderSettings(w http.ResponseWriter, r *http.Request) {
	destination := formValue(r, "default_destination")
	if destination != "" {
		clean, err := downloader.ValidateDestination(destination)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		destination = clean
	}
	concurrency, err := strconv.Atoi(formValue(r, "concurrency"))
	if err != nil || concurrency < 1 || concurrency > maxConcurrency {
		a.fail(w, r, fmt.Errorf("downloads simultâneos: escolha de 1 a %d", maxConcurrency))
		return
	}
	if err := a.Config.Update(func(c *config.Config) {
		c.Downloader.DefaultDestination, c.Downloader.Concurrency = destination, concurrency
	}); err != nil {
		a.fail(w, r, err)
		return
	}
	a.notice(w, "Preferências de download salvas.")
}

func (a *App) updatesPartial(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "updates", a.Upgrade.Snapshot())
}

func (a *App) checkUpdates(w http.ResponseWriter, r *http.Request) {
	go func() {
		if err := a.Upgrade.CheckAndApply(context.Background()); err != nil {
			a.Log("verificação manual de atualizações: " + err.Error())
		}
	}()
	a.notice(w, "Procurando atualizações…")
}

func (a *App) restart(w http.ResponseWriter, r *http.Request) {
	if err := a.Restart(); err != nil {
		a.fail(w, r, err)
		return
	}
	a.notice(w, "Reiniciando o Acervo. Recarregue a página pelo ícone da bandeja em alguns segundos.")
}

func (a *App) uninstall(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("confirm") != "DESINSTALAR" {
		a.fail(w, r, errors.New("para desinstalar, digite DESINSTALAR no campo de confirmação"))
		return
	}
	if err := a.Uninstall(); err != nil {
		a.fail(w, r, err)
		return
	}
	a.notice(w, "O Acervo foi desinstalado e vai fechar. As homilias e os vídeos baixados continuam nas pastas.")
}
