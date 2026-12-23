package ytdlp

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Options são as escolhas da tela de downloads. Os nomes em JSON são os que
// o histórico e as predefinições salvas já usam.
type Options struct {
	Container string `json:"container"`
	Codec     string `json:"codec"`
	MaxHeight int    `json:"max_height"`
	// AudioFormat definido faz o download ser só de áudio.
	AudioFormat    string          `json:"audio_format"`
	Subtitles      SubtitleOptions `json:"subtitles"`
	Thumbnail      string          `json:"thumbnail"`
	EmbedMetadata  bool            `json:"embed_metadata"`
	EmbedChapters  bool            `json:"embed_chapters"`
	SponsorBlock   string          `json:"sponsorblock"`
	Playlist       PlaylistOptions `json:"playlist"`
	Filename       string          `json:"filename"`
	CustomTemplate string          `json:"custom_template"`
	RateLimit      string          `json:"rate_limit"`
	CookiesBrowser string          `json:"cookies_browser"`
	SkipDownloaded bool            `json:"skip_downloaded"`
}

// SubtitleOptions são as escolhas de legenda.
type SubtitleOptions struct {
	Download  bool     `json:"download"`
	Languages []string `json:"languages"`
	Auto      bool     `json:"auto"`
	Embed     bool     `json:"embed"`
}

// PlaylistOptions dizem o que baixar de uma playlist.
type PlaylistOptions struct {
	Whole   bool   `json:"whole"`
	Items   string `json:"items"`
	Reverse bool   `json:"reverse"`
}

// DefaultPreset vale quando o pedido não diz qual.
const DefaultPreset = "best_video"

type preset struct {
	maxHeight   int
	audioFormat string
}

var presets = map[string]preset{
	DefaultPreset: {},
	"video_1080":  {maxHeight: 1080},
	"video_720":   {maxHeight: 720},
	"video_480":   {maxHeight: 480},
	"audio_mp3":   {audioFormat: "mp3"},
	"audio_m4a":   {audioFormat: "m4a"},
	"audio_opus":  {audioFormat: "opus"},
}

var filenameTemplates = map[string]string{
	"title":         "%(title)s.%(ext)s",
	"channel_title": "%(channel,uploader)s - %(title)s.%(ext)s",
	// Fora de playlist o índice não existe, e o prefixo some junto com ele.
	"index_title": "%(playlist_index&{:03d} - |)s%(title)s.%(ext)s",
}

var (
	rateLimitPattern     = regexp.MustCompile(`(?i)^\d+(\.\d+)?[KMG]?$`)
	playlistItemsPattern = regexp.MustCompile(`^[\d:,\-\s]+$`)
	languagePattern      = regexp.MustCompile(`^([A-Za-z]{2,3}(-[A-Za-z0-9]+)?|all)$`)
)

// ParseOptions junta a predefinição com as escolhas da pessoa, que valem por
// cima. Uma escolha ausente ou nula mantém o valor da predefinição.
func ParseOptions(presetName string, overrides map[string]any) (Options, error) {
	base, known := presets[presetName]
	if !known {
		return Options{}, fmt.Errorf("predefinição desconhecida: %s", presetName)
	}
	options := Options{
		MaxHeight: base.maxHeight, AudioFormat: base.audioFormat,
		Subtitles: SubtitleOptions{Languages: []string{"pt", "en"}},
		Thumbnail: "none", SponsorBlock: "none", Filename: "title",
		EmbedMetadata: true, EmbedChapters: true,
		Playlist: PlaylistOptions{Whole: true},
	}
	data, err := json.Marshal(overrides)
	if err != nil {
		return Options{}, err
	}
	if err := json.Unmarshal(data, &options); err != nil {
		return Options{}, fmt.Errorf("opções do download inválidas: %w", err)
	}
	return options, options.validate()
}

func (o Options) validate() error {
	choices := []struct {
		label, value string
		allowed      []string
	}{
		{"contêiner", o.Container, []string{"", "mp4", "mkv", "webm"}},
		{"codec", o.Codec, []string{"", "compatible", "efficient"}},
		{"formato de áudio", o.AudioFormat, []string{"", "mp3", "m4a", "opus"}},
		{"modo de miniatura", o.Thumbnail, []string{"none", "embed", "save"}},
		{"modo do SponsorBlock", o.SponsorBlock, []string{"none", "remove", "mark"}},
		{"modelo de nome", o.Filename, []string{"title", "channel_title", "index_title", "custom"}},
		{"navegador", o.CookiesBrowser, []string{"", "firefox", "chrome", "edge", "brave", "chromium", "opera", "vivaldi", "safari"}},
	}
	for _, choice := range choices {
		if !slices.Contains(choice.allowed, choice.value) {
			return fmt.Errorf("%s inválido: %s", choice.label, choice.value)
		}
	}
	if o.MaxHeight < 0 {
		return errors.New("a resolução máxima precisa ser um número positivo")
	}
	if o.RateLimit != "" && !rateLimitPattern.MatchString(o.RateLimit) {
		return errors.New("limite de velocidade inválido. Exemplos: 500K, 2M")
	}
	if o.Playlist.Items != "" && !playlistItemsPattern.MatchString(o.Playlist.Items) {
		return errors.New("itens da playlist inválidos. Exemplo: 1-10,15")
	}
	for _, language := range o.Subtitles.Languages {
		if !languagePattern.MatchString(language) {
			return fmt.Errorf("idioma de legenda inválido: %s", language)
		}
	}
	if o.Filename == "custom" {
		switch strings.TrimSpace(o.CustomTemplate) {
		case "":
			return errors.New("informe o modelo de nome personalizado")
		case "-":
			// Para o yt-dlp, "-" manda o vídeo para a saída em vez de um arquivo.
			return errors.New("modelo de nome personalizado inválido")
		}
	}
	return nil
}

// videoFormat é o seletor de formato para vídeo. "Compatível" prefere H.264
// com AAC, que qualquer TV ou celular toca, e cai para o melhor disponível.
// Sem preferência, o yt-dlp escolhe, o que costuma dar AV1 ou VP9.
func (o Options) videoFormat() string {
	height := ""
	if o.MaxHeight > 0 {
		height = "[height<=" + strconv.Itoa(o.MaxHeight) + "]"
	}
	generic := "bv*" + height + "+ba/b" + height
	if o.Codec == "compatible" {
		return "bv*[vcodec^=avc1]" + height + "+ba[acodec^=mp4a]/b[vcodec^=avc1]" + height + "/" + generic
	}
	if o.Container == "webm" {
		return "bv*[ext=webm]" + height + "+ba[ext=webm]/b[ext=webm]" + height + "/" + generic
	}
	return generic
}

// arguments traduz as escolhas para a linha de comando do yt-dlp.
func (o Options) arguments() []string {
	var arguments []string
	add := func(values ...string) { arguments = append(arguments, values...) }

	template, ready := filenameTemplates[o.Filename]
	if !ready {
		template = strings.TrimSpace(o.CustomTemplate)
	}
	add("--output", template)

	audioOnly := o.AudioFormat != ""
	if audioOnly {
		add("--format", "ba/b", "--extract-audio", "--audio-format", o.AudioFormat, "--audio-quality", "0")
	} else {
		add("--format", o.videoFormat())
		switch o.Container {
		case "":
		case "webm":
			// Se as faixas não couberem num webm, o mkv aceita qualquer coisa.
			add("--merge-output-format", "webm/mkv")
		default:
			add("--merge-output-format", o.Container)
		}
	}

	if o.Subtitles.Download || o.Subtitles.Embed {
		add("--write-subs", "--sub-langs", strings.Join(o.Subtitles.Languages, ","))
		if o.Subtitles.Auto {
			add("--write-auto-subs")
		}
		if o.Subtitles.Embed && !audioOnly {
			add("--embed-subs")
		}
	}

	switch o.Thumbnail {
	case "embed":
		add("--embed-thumbnail")
	case "save":
		add("--write-thumbnail")
	}
	if o.EmbedMetadata {
		add("--embed-metadata")
	}
	if o.EmbedChapters && !audioOnly {
		add("--embed-chapters")
	}
	switch o.SponsorBlock {
	case "remove":
		add("--sponsorblock-remove", "default")
	case "mark":
		add("--sponsorblock-mark", "all")
	}

	if !o.Playlist.Whole {
		add("--no-playlist")
	} else {
		if o.Playlist.Items != "" {
			add("--playlist-items", strings.ReplaceAll(o.Playlist.Items, " ", ""))
		}
		if o.Playlist.Reverse {
			add("--playlist-reverse")
		}
	}

	if o.RateLimit != "" {
		add("--limit-rate", strings.ToUpper(o.RateLimit))
	}
	if o.CookiesBrowser != "" {
		add("--cookies-from-browser", o.CookiesBrowser)
	}
	return arguments
}
