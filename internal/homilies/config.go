package homilies

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

const (
	defaultPlaylist = "https://youtube.com/playlist?list=PL9pnZMVyWSpiTea9HZIprdGWo4SWv8m_h"
	defaultFormat   = "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best"
)

// ErrIncompleteConfig indica que a pasta das homilias ainda não foi definida.
var ErrIncompleteConfig = errors.New("a pasta das homilias ainda não foi definida")

// Config é o config.json das homilias. Os nomes dos campos são os que as
// instalações existentes já têm gravados.
type Config struct {
	DestinationDir string `json:"destination_dir"`
	// StagingDir recebe o download e fica fora do OneDrive de propósito:
	// dentro dele, cada arquivo parcial seria enviado para a nuvem.
	StagingDir  string `json:"staging_dir"`
	DataDir     string `json:"data_dir"`
	PlaylistURL string `json:"playlist_url"`
	VideoFormat string `json:"video_format"`
	// RecoveryWindow é quantas posições da playlist são reexaminadas a cada
	// vez. É medida em posições porque a listagem não traz datas; 120 cobre
	// uns quatro meses de homilias diárias.
	RecoveryWindow int `json:"recovery_window"`
	// SafetyLimit interrompe sem baixar nada quando há novidades demais, o
	// que indica estado perdido ou playlist reordenada.
	SafetyLimit int `json:"safety_limit"`
	MaxAttempts int `json:"max_attempts"`
	// ManualNumbers fixa números fora da sequência (ID → "1558a").
	ManualNumbers        map[string]string `json:"manual_numbers"`
	WindowsNotifications bool              `json:"windows_notifications"`
}

func defaultConfig() Config {
	return Config{
		PlaylistURL: defaultPlaylist, VideoFormat: defaultFormat,
		RecoveryWindow: 120, SafetyLimit: 30, MaxAttempts: 5,
		ManualNumbers: map[string]string{}, WindowsNotifications: true,
	}
}

func (c Config) stateFile() string { return filepath.Join(c.DataDir, "state.json") }

// DefaultDataDir é onde ficam o estado e o log: na máquina e fora do
// OneDrive, porque dois computadores gravando o mesmo arquivo dariam
// conflito. O nome é o das instalações existentes.
func DefaultDataDir() (string, error) {
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, "HomiliasSync"), nil
		}
		return "", errors.New("LOCALAPPDATA não definida")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "homiliassync"), nil
}

// likelyDestination é um palpite para a primeira execução: a pasta Homilias
// do OneDrive, da conta corporativa ou da pessoal.
func likelyDestination() string {
	candidates := []string{os.Getenv("OneDriveCommercial"), os.Getenv("OneDriveConsumer"), os.Getenv("OneDrive")}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, "OneDrive"))
	}
	for _, root := range candidates {
		if info, err := os.Stat(root); root != "" && err == nil && info.IsDir() {
			return filepath.Join(root, "Homilias")
		}
	}
	return ""
}

// readConfig lê o arquivo e completa o que faltar. changed diz se o
// resultado difere do que está gravado.
func readConfig(path, defaultDataDir string) (config Config, changed bool, err error) {
	config = defaultConfig()
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		changed = true
	case err != nil:
		return Config{}, false, err
	default:
		if changed, err = decodeWithLegacy(data, legacyConfigKeys, &config); err != nil {
			return Config{}, false, fmt.Errorf("ler %s: %w", filepath.Base(path), err)
		}
	}
	if config.DataDir == "" {
		config.DataDir, changed = defaultDataDir, true
	}
	if config.StagingDir == "" {
		config.StagingDir, changed = filepath.Join(config.DataDir, "staging"), true
	}
	if config.DestinationDir == "" {
		if config.DestinationDir = likelyDestination(); config.DestinationDir != "" {
			changed = true
		}
	}
	return config, changed, nil
}
