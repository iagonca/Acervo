// Package config guarda as preferências e o estado do app em config.json.
//
// Preferências são o que a pessoa escolhe na tela (horário da sincronização,
// pasta padrão dos downloads). Estado é o que o app anota para si (última
// sincronização agendada, última busca por atualizações). Os dois ficam no mesmo arquivo
// porque são poucos campos, e separar não traria nada.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/iagonca/Acervo/internal/atomicfile"
)

// FileName é o nome do arquivo dentro da pasta do app.
const FileName = "config.json"

// Schedule é o horário diário da sincronização de homilias.
type Schedule struct {
	Enabled bool `json:"enabled"`
	// Time está no formato HH:MM, no fuso da máquina.
	Time string `json:"time"`
}

// Downloader são as preferências da tela "Baixar".
type Downloader struct {
	DefaultDestination string `json:"default_destination"`
	Concurrency        int    `json:"concurrency"`
}

// Config é todo o conteúdo de config.json.
type Config struct {
	Schedule   Schedule   `json:"schedule"`
	Downloader Downloader `json:"downloader"`

	// LastScheduledRun é quando a sincronização agendada rodou pela última
	// vez. É o que permite recuperar o horário perdido com o PC desligado.
	LastScheduledRun time.Time `json:"last_scheduled_run"`
	UpdateCheckedAt  time.Time `json:"update_checked_at"`

	// SetupCompleted marca o fim do assistente da primeira execução.
	SetupCompleted bool `json:"setup_completed"`
}

// Default devolve a configuração de uma instalação nova.
func Default() Config {
	return Config{
		Schedule:   Schedule{Enabled: true, Time: "07:00"},
		Downloader: Downloader{Concurrency: 2},
	}
}

// ErrUnreadable indica um config.json que não é um JSON válido.
var ErrUnreadable = errors.New("config.json ilegível")

// Load lê o arquivo. Ausente, devolve os valores padrão sem erro.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	cfg.normalize()
	return cfg, nil
}

// Save grava de forma atômica.
func Save(path string, cfg Config) error {
	cfg.normalize()
	return atomicfile.WriteJSON(path, cfg)
}

// normalize corrige valores ausentes ou fora de faixa vindos de um arquivo
// antigo ou editado à mão.
func (c *Config) normalize() {
	if c.Schedule.Time == "" {
		c.Schedule.Time = Default().Schedule.Time
	}
	c.Downloader.Concurrency = min(max(c.Downloader.Concurrency, 1), 5)
}
