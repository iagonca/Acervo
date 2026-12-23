package downloader

import (
	"cmp"
	"errors"
	"sort"
	"strings"

	"github.com/iagonca/Acervo/internal/atomicfile"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

// UserPreset é uma combinação de opções que a pessoa salvou com um nome,
// por cima de uma das predefinições prontas.
type UserPreset struct {
	Name      string         `json:"name"`
	Preset    string         `json:"preset"`
	Options   map[string]any `json:"options,omitempty"`
	ExtraArgs string         `json:"extra_args,omitempty"`
}

// Presets devolve as predefinições salvas, em ordem alfabética.
func (m *Module) Presets() []UserPreset {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.readPresets()
}

func (m *Module) readPresets() []UserPreset {
	presets, err := readList[UserPreset](m.deps.Layout.DownloaderPresets())
	if err != nil {
		m.deps.Log("predefinições: " + err.Error())
	}
	if presets == nil {
		presets = []UserPreset{}
	}
	return presets
}

// SavePreset grava uma predefinição, substituindo a de mesmo nome.
func (m *Module) SavePreset(preset UserPreset) error {
	preset.Name = strings.TrimSpace(preset.Name)
	if preset.Name == "" {
		return errors.New("dê um nome para a predefinição")
	}
	if _, _, err := parseChoices(cmp.Or(preset.Preset, ytdlp.DefaultPreset), preset.Options, preset.ExtraArgs); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	presets := m.readPresets()
	replaced := false
	for i := range presets {
		if strings.EqualFold(presets[i].Name, preset.Name) {
			presets[i], replaced = preset, true
		}
	}
	if !replaced {
		presets = append(presets, preset)
	}
	sort.Slice(presets, func(i, j int) bool {
		return strings.ToLower(presets[i].Name) < strings.ToLower(presets[j].Name)
	})
	return atomicfile.WriteJSON(m.deps.Layout.DownloaderPresets(), presets)
}

// DeletePreset apaga uma predefinição pelo nome.
func (m *Module) DeletePreset(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	presets := m.readPresets()
	kept := presets[:0]
	for _, preset := range presets {
		if !strings.EqualFold(preset.Name, name) {
			kept = append(kept, preset)
		}
	}
	if len(kept) == len(presets) {
		return ErrNotFound
	}
	return atomicfile.WriteJSON(m.deps.Layout.DownloaderPresets(), kept)
}
