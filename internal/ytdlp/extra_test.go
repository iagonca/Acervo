package ytdlp

import (
	"strings"
	"testing"
)

func TestExtraOptionsAreNormalized(t *testing.T) {
	cases := map[string]string{
		"":                                     "",
		"--sub-format srt  --retries=20":       "--sub-format=srt|--retries=20",
		"-r 2M -x":                             "--limit-rate=2M|--extract-audio",
		`--match-filters "title ~= 'a b' & x"`: "--match-filters=title ~= 'a b' & x",
		`--sub-format 'a\b' --format "a\"\c"`:  `--sub-format=a\b|--format=a"\c`,
		// Um valor que parece opção continua sendo valor.
		"--format --exec": "--format=--exec",
		"--sub-langs ''":  "--sub-langs=",
	}
	for text, want := range cases {
		got, err := ParseExtra(text)
		if err != nil || strings.Join(got, "|") != want {
			t.Errorf("%s: %q, %v", text, got, err)
		}
	}
}

func TestExtraOptionsOutsideTheListAreRefused(t *testing.T) {
	for _, text := range []string{
		"--exec calc", "--exec=calc", "--exec-b calc", "--exe calc", "-x --exec calc", "--EXEC calc",
		"--exec-before-download calc", "--netrc-cmd calc", "--netrc-c calc",
		"--downloader curl", "--external-downloader curl", "--downloader-args x", "--ppa ffmpeg:-y", "--postprocessor-args x",
		"--config-locations /x", "--plugin-dirs /x", "--use-postprocessor x", "--ffmpeg-location /x",
		"--js-runtimes node", "--remote-components ejs:github", "--alias a b", "--update-to x@y", "-U",
		"--enable-file-urls", "--no-check-certificates", "--cookies /x", "--batch-file /x", "-a /x",
		"--load-info-json /x", "--print-to-file a b", "-o /x", "-xo /x", "-P /x", "--proxy http://x",
		"--sub-form srt", "--retries", "--extract-audio=1", "https://exemplo.com", "--", "-", "=", `''`, `--format "x`, `x\`,
		"--no-quiet", "--quiet", "--no-progress", "--print x", "--simulate",
	} {
		if got, err := ParseExtra(text); err == nil {
			t.Errorf("%s: aceito como %q", text, got)
		}
	}
}
