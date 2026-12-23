package ui

import (
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadsPageShowsFormAndDefaults(t *testing.T) {
	ta := newTestApp(t, true)
	expectContains(t, ta.do("GET", "/downloads", nil), "Baixar vídeos", "Vídeo até 720p", "Só áudio (MP3)",
		"Opções avançadas", "Opções do yt-dlp", "Nada baixando agora", "Downloads")
}

func TestFormBecomesServiceRequest(t *testing.T) {
	form := url.Values{
		"urls":                    {"https://youtu.be/a\nhttps://youtu.be/b\nhttps://youtu.be/a"},
		"destination":             {"/tmp/x"},
		"preset":                  {"audio_mp3"},
		"opt.container":           {""},
		"opt.thumbnail":           {"embed"},
		"opt.max_height":          {"720"},
		"opt.embed_metadata":      {"on"},
		"opt.subtitles.download":  {"on"},
		"opt.subtitles.languages": {"pt, es"},
		"opt.playlist.whole":      {"no"},
		"opt.playlist.items":      {"1-3"},
		"extra_args":              {"--embed-chapters"},
	}
	r := httptest.NewRequest("POST", "/downloads", nil)
	r.Form = form
	request := requestFromForm(r)

	if len(request.URLs) != 2 || request.Preset != "audio_mp3" || request.ExtraArgs != "--embed-chapters" {
		t.Fatalf("pedido = %+v", request)
	}
	options := request.Options
	if _, set := options["container"]; set {
		t.Error("campo vazio não deveria entrar (vale a predefinição)")
	}
	if options["thumbnail"] != "embed" || options["max_height"] != 720 || options["embed_metadata"] != true || options["embed_chapters"] != false {
		t.Errorf("opções = %v", options)
	}
	subtitles := options["subtitles"].(map[string]any)
	if subtitles["download"] != true || len(subtitles["languages"].([]string)) != 2 {
		t.Errorf("legendas = %v", subtitles)
	}
	playlist := options["playlist"].(map[string]any)
	if playlist["whole"] != false || playlist["items"] != "1-3" {
		t.Errorf("playlist = %v", playlist)
	}
}

func TestEnqueueAndQueuePartial(t *testing.T) {
	ta := newTestApp(t, true)
	destination := filepath.Join(ta.layout.Root, "Videos")
	w := ta.do("POST", "/downloads", url.Values{"urls": {"https://youtu.be/a"}, "destination": {destination}, "preset": {"video_720"}})
	expectContains(t, w, "1 link na fila")
	if w.Header().Get("HX-Trigger") != "download-queued" {
		t.Fatal("o formulário não foi avisado para limpar os links")
	}
	expectContains(t, ta.do("GET", "/partials/downloads/queue", nil), "https://youtu.be/a", "na fila", "Vídeo até 720p", "Cancelar")

	jobs := ta.app.Downloader.Jobs()
	expectContains(t, ta.do("POST", "/downloads/"+jobs[0].ID+"/cancel", nil), "Pedido cancelado")
	expectContains(t, ta.do("GET", "/partials/downloads/queue", nil), "Histórico", "cancelado", "Tentar de novo")
}

func TestEnqueueErrorsGoToFlash(t *testing.T) {
	ta := newTestApp(t, true)
	w := ta.do("POST", "/downloads", url.Values{"urls": {""}, "destination": {"/tmp"}})
	expectContains(t, w, "informe pelo menos um link")
	w = ta.do("POST", "/downloads", url.Values{"urls": {"https://youtu.be/a"}, "destination": {ta.layout.Root}, "extra_args": {"--exec calc"}})
	expectContains(t, w, "--exec", "não é aceita")
}

func TestInspectShowsSummary(t *testing.T) {
	ta := newTestApp(t, true)
	ta.ytdlpOutput = `{"title": "Homilia", "channel": "Padre", "duration": 450, "formats": [{"height": 720, "vcodec": "avc1"}, {"height": 480, "vcodec": "avc1"}], "subtitles": {"pt": []}, "thumbnail": "https://evil.example/x.jpg"}`
	w := ta.do("POST", "/downloads/inspect", url.Values{"urls": {"https://youtu.be/a\nhttps://youtu.be/b"}})
	expectContains(t, w, "Homilia", "7 min 30 s", "720p, 480p", "Legendas: pt", "mais 1 link")
	if strings.Contains(w.Body.String(), "evil.example") {
		t.Error("miniatura de fora do YouTube não pode aparecer")
	}
}

func TestPresetsSaveAndDelete(t *testing.T) {
	ta := newTestApp(t, true)
	w := ta.do("POST", "/downloads/presets", url.Values{"new_preset_name": {"Aulas"}, "preset": {"video_720"}, "urls": {""}})
	if w.Header().Get("HX-Redirect") == "" {
		t.Fatalf("salvar deveria recarregar a página: %s", w.Body.String())
	}
	expectContains(t, ta.do("GET", "/downloads", nil), "Predefinição salva", "Aulas")
	ta.do("POST", "/downloads/presets/delete", url.Values{"preset_name": {"Aulas"}})
	if len(ta.app.Downloader.Presets()) != 0 {
		t.Fatal("a predefinição não foi apagada")
	}
}
