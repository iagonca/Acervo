package ytdlp

import (
	"cmp"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// O serviço de downloads era em Python. testdata/options.json guarda os
// argumentos que ele montava em combinações aleatórias de opções, inclusive
// inválidas (sem "arguments"). ACERVO_GOLDEN_OPTIONS aponta para outro
// arquivo no mesmo formato.
func TestOptionsMatchThePythonService(t *testing.T) {
	data, err := os.ReadFile(cmp.Or(os.Getenv("ACERVO_GOLDEN_OPTIONS"), "testdata/options.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Preset    string
		Options   map[string]any
		Arguments []string
	}
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d casos, %v", len(cases), err)
	}
	for _, c := range cases {
		options, err := ParseOptions(c.Preset, c.Options)
		if (err != nil) != (c.Arguments == nil) {
			t.Fatalf("%s %v: erro = %v, esperado %v", c.Preset, c.Options, err, c.Arguments)
		}
		if err == nil && !slices.Equal(options.arguments(), c.Arguments) {
			t.Fatalf("%s %v:\n%q\nesperado\n%q", c.Preset, c.Options, options.arguments(), c.Arguments)
		}
	}
}

func TestCustomNameCannotSendTheVideoToTheOutput(t *testing.T) {
	if _, err := ParseOptions(DefaultPreset, map[string]any{"filename": "custom", "custom_template": " - "}); err == nil {
		t.Fatal(`"-" foi aceito como nome`)
	}
}
