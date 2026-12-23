package homilies

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/iagonca/Acervo/internal/process"
	"github.com/iagonca/Acervo/internal/ytdlp"
)

const probeTimeout = 30 * time.Second

var embeddedURLPattern = regexp.MustCompile(`(?:v=|youtu\.be/)([A-Za-z0-9_-]{11})`)

// urlTags são os campos onde a URL de origem pode estar. O yt-dlp a grava em
// "comment"; os outros cobrem versões e formatos diferentes.
var urlTags = []string{"comment", "purl", "PURL", "description"}

// ReadVideoID devolve uma função que lê, com o ffprobe, o ID do YouTube que o
// download gravou no arquivo. Os arquivos antigos não têm e devolvem "".
func ReadVideoID(runner process.Runner, ffprobe func() string) func(context.Context, string) (string, error) {
	return func(ctx context.Context, path string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, probeTimeout)
		defer cancel()
		result, err := runner.Run(ctx, process.Command{
			Program: ffprobe(),
			Args:    []string{"-v", "quiet", "-print_format", "json", "-show_format", path},
			Env:     ytdlp.Environment(), OnlyEnv: true,
		})
		if err != nil {
			return "", err
		}
		return videoIDFromProbe(result.Stdout)
	}
}

func videoIDFromProbe(output []byte) (string, error) {
	var data struct {
		Format struct {
			Tags map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err := json.Unmarshal(output, &data); err != nil {
		return "", err
	}
	for _, tag := range urlTags {
		if match := embeddedURLPattern.FindStringSubmatch(data.Format.Tags[tag]); match != nil {
			return match[1], nil
		}
	}
	return "", nil
}
