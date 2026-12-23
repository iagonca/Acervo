package ytdlp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
)

// Inspection é o que um link contém, antes de baixar.
type Inspection struct {
	Title      string
	Channel    string
	Duration   float64
	Thumbnail  string
	IsPlaylist bool
	// Count é o número de vídeos de uma playlist.
	Count int
	// Heights são as resoluções de um vídeo, da maior para a menor.
	Heights       []int
	Subtitles     []string
	AutoSubtitles bool
}

// Inspect consulta um link sem baixar nada. De uma playlist vem só a listagem
// rasa: consultar cada vídeo levaria minutos.
func (c Client) Inspect(ctx context.Context, url string) (Inspection, error) {
	result, err := c.query(ctx, []string{"--quiet", "--flat-playlist", "--dump-single-json"}, url)
	if err != nil {
		return Inspection{}, err
	}
	var info *struct {
		Type      string                     `json:"_type"`
		Title     string                     `json:"title"`
		Channel   string                     `json:"channel"`
		Uploader  string                     `json:"uploader"`
		Duration  float64                    `json:"duration"`
		Thumbnail string                     `json:"thumbnail"`
		Count     int                        `json:"playlist_count"`
		Entries   []json.RawMessage          `json:"entries"`
		Subtitles map[string]json.RawMessage `json:"subtitles"`
		Automatic map[string]json.RawMessage `json:"automatic_captions"`
		Formats   []struct {
			Height     int    `json:"height"`
			VideoCodec string `json:"vcodec"`
		} `json:"formats"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(result.Stdout), &info); err != nil || info == nil {
		return Inspection{}, c.failure(result.Stderr)
	}
	inspection := Inspection{
		Title: info.Title, Channel: cmp.Or(info.Channel, info.Uploader),
		Duration: info.Duration, Thumbnail: info.Thumbnail,
		IsPlaylist:    info.Type == "playlist" || info.Entries != nil,
		Count:         cmp.Or(info.Count, len(info.Entries)),
		Subtitles:     slices.Sorted(maps.Keys(info.Subtitles)),
		AutoSubtitles: len(info.Automatic) > 0,
	}
	for _, format := range info.Formats {
		if format.Height > 0 && format.VideoCodec != "" && format.VideoCodec != "none" {
			inspection.Heights = append(inspection.Heights, format.Height)
		}
	}
	slices.Sort(inspection.Heights)
	inspection.Heights = slices.Compact(inspection.Heights)
	slices.Reverse(inspection.Heights)
	return inspection, nil
}
