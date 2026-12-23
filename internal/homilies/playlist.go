package homilies

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Erros de um link que não serve como playlist.
var (
	ErrNotYouTube  = errors.New("O link não é do YouTube.")
	ErrNotPlaylist = errors.New(`O link não contém uma playlist (falta "list=").`)
)

var playlistIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{10,64}$`)

// NormalizePlaylistURL aceita link de playlist, link de vídeo com "list=" ou o
// ID puro. Devolve sempre a forma que o yt-dlp trata como playlist.
func NormalizePlaylistURL(text string) (string, error) {
	id := strings.TrimSpace(text)
	if !playlistIDPattern.MatchString(id) || strings.HasPrefix(id, "http") {
		if !strings.Contains(id, "://") {
			id = "https://" + id
		}
		link, err := url.Parse(id)
		if err != nil {
			return "", ErrNotYouTube
		}
		host := strings.ToLower(link.Hostname())
		if host != "youtu.be" && host != "youtube.com" && !strings.HasSuffix(host, ".youtube.com") {
			return "", ErrNotYouTube
		}
		id = link.Query().Get("list")
		if !playlistIDPattern.MatchString(id) {
			return "", ErrNotPlaylist
		}
	}
	return "https://www.youtube.com/playlist?list=" + id, nil
}

func watchURL(videoID string) string { return "https://www.youtube.com/watch?v=" + videoID }
