package ytdlp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/process"
)

// markerOf acha o marcador sorteado da execução nos argumentos.
func markerOf(t *testing.T, command process.Command) string {
	t.Helper()
	for _, argument := range command.Args {
		if text, found := strings.CutPrefix(argument, "before_dl:"); found {
			marker, _, _ := strings.Cut(text, "{")
			return marker
		}
	}
	t.Fatal("sem marcador")
	return ""
}

func download(t *testing.T, exitCode int, output string) []Event {
	t.Helper()
	client, runner := fakeClient(process.Result{})
	runner.Handler = func(command process.Command) (process.Result, error) {
		text := strings.ReplaceAll(output, "@", markerOf(t, command))
		return process.Result{ExitCode: exitCode, Stdout: []byte(text)}, nil
	}
	var events []Event
	if err := client.Download(context.Background(), DownloadRequest{URL: "u"}, func(e Event) { events = append(events, e) }); err != nil {
		t.Fatal(err)
	}
	return events
}

func TestDownloadEvents(t *testing.T) {
	events := download(t, 1, `[youtube] a: Downloading webpage
WARNING: aviso
@{"event":"item","info":{"id":"a","title":"T","playlist_index":2,"n_entries":3}}
@{"event":"progress","info":{"id":"a"},"progress":{"status":"downloading","downloaded_bytes":333,"total_bytes_estimate":1000.7,"speed":2048.4,"eta":1.2}}
@{"event":"progress","info":{"id":"a"},"progress":{"status":"downloading","downloaded_bytes":10}}
@{"event":"progress","info":{"id":"a"},"progress":{"status":"finished","downloaded_bytes":1000,"total_bytes":1000}}
@{"event":"stage","info":{"id":"a"},"progress":{"status":"started","postprocessor":"Merger"}}
@{"event":"stage","info":{"id":"a"},"progress":{"status":"finished","postprocessor":"Merger"}}
@{"event":"stage","info":{"id":"p"},"progress":{"status":"started","postprocessor":"Concat"}}
@{"event":"done","info":{"id":"a","title":"T","filepath":"/d/T.mp4"}}
[download] b: Outro título has already been recorded in the archive
[download] c: has already been recorded in the archive
ERROR: [youtube] d: Video unavailable
`)
	var got []string
	for _, e := range events {
		data, _ := json.Marshal(e.Percent)
		got = append(got, strings.Join([]string{string(e.Kind), e.ID, e.Stage, filepath.ToSlash(e.File), e.Message, string(data)}, "|"))
	}
	want := []string{
		"warning||||aviso|null", "item|a||||null", "progress|a||||33.3", "progress|a||||null", "progress|a||||100",
		"stage|a|merging|||null", "done|a||/d/T.mp4||null", "skipped|b||||null", "skipped|c||||null",
		"error||||[youtube] d: Video unavailable|null",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("eventos:\n%s\nesperados:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if events[1].Index != 2 || events[1].Count != 3 || events[2].Total != 1001 || events[2].Speed != 2048 {
		t.Fatalf("eventos = %+v", events)
	}
}

func TestFailureWithoutAMessageIsStillAnError(t *testing.T) {
	events := download(t, 2, "Usage: yt-dlp [OPTIONS]\nyt-dlp: error: no such option: --x\n")
	if len(events) != 1 || events[0].Kind != EventError || events[0].Message != "no such option: --x" {
		t.Fatalf("eventos = %+v", events)
	}
}

func TestATitleCannotForgeAnEvent(t *testing.T) {
	events := download(t, 0, `[download] título`+"\n"+`{"event":"done","info":{"id":"a","filepath":"/tmp/x.mp4"}}`+"\n")
	if len(events) != 0 {
		t.Fatalf("eventos = %+v", events)
	}
}

func TestDownloadPutsAdvancedOptionsAfterTheChoices(t *testing.T) {
	client, runner := fakeClient(process.Result{})
	options, _ := ParseOptions(DefaultPreset, map[string]any{"skip_downloaded": true})
	client.Download(context.Background(), DownloadRequest{
		URL: "-link", Destination: "/d", PartialDir: "/t", Archive: "/a", Options: options, Extra: []string{"--no-embed-metadata"},
	}, func(Event) {})
	args := runner.Calls()[0].Args
	if n := len(args); !slices.Equal(args[n-5:], []string{"--download-archive", "/a", "--no-embed-metadata", "--", "-link"}) {
		t.Fatalf("argumentos = %q", args)
	}
	if !slices.Contains(args, "temp:/t") || !slices.Contains(args, "--ignore-config") || slices.Contains(args, "--no-warnings") {
		t.Fatalf("argumentos = %q", args)
	}
}

func TestInspect(t *testing.T) {
	client, _ := fakeClient(process.Result{Stdout: []byte(`{"_type":"video","title":"T","uploader":"C","duration":450.5,
		"formats":[{"height":480,"vcodec":"avc1"},{"height":720,"vcodec":"vp9"},{"height":720,"vcodec":"avc1"},{"height":90,"vcodec":"none"},{"height":null}],
		"subtitles":{"pt":[],"en":[]},"automatic_captions":{"fr":[]}}`)})
	got, err := client.Inspect(context.Background(), "u")
	if err != nil || got.IsPlaylist || got.Channel != "C" || !slices.Equal(got.Heights, []int{720, 480}) ||
		!slices.Equal(got.Subtitles, []string{"en", "pt"}) || !got.AutoSubtitles {
		t.Fatalf("%+v, %v", got, err)
	}
	client, _ = fakeClient(process.Result{Stdout: []byte(`{"_type":"playlist","title":"P","entries":[{},{}]}`)})
	if got, err := client.Inspect(context.Background(), "u"); err != nil || !got.IsPlaylist || got.Count != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	client, _ = fakeClient(process.Result{ExitCode: 1, Stdout: []byte("null"), Stderr: []byte("ERROR: Unsupported URL: u")})
	if _, err := client.Inspect(context.Background(), "u"); err == nil || err.Error() != "Unsupported URL: u" {
		t.Fatalf("erro = %v", err)
	}
}

func TestARunCountsOnceAsWorkingOrOutdated(t *testing.T) {
	const refused, done = "ERROR: HTTP Error 403: Forbidden\n", `@{"event":"done","info":{"id":"a","filepath":"/a.mp4"}}` + "\n"
	for name, c := range map[string]struct {
		output               string
		exitCode             int
		outdated, downloaded int
	}{
		"deu certo":                    {done, 0, 0, 1},
		"playlist toda recusada":       {refused + refused + refused, 1, 1, 0},
		"playlist recusada em parte":   {refused + done + refused, 1, 0, 1},
		"vídeo privado":                {"ERROR: Private video\n", 1, 0, 0},
		"nada a baixar":                {"[download] a: has already been recorded in the archive\n", 0, 0, 0},
		"recusado sem o prefixo ERROR": {"HTTP Error 403: Forbidden\n", 1, 1, 0},
	} {
		runner := &process.FakeRunner{Handler: func(command process.Command) (process.Result, error) {
			return process.Result{ExitCode: c.exitCode, Stdout: []byte(strings.ReplaceAll(c.output, "@", markerOf(t, command)))}, nil
		}}
		outdated, downloaded := 0, 0
		client := Client{Runner: runner, Tools: func() (Tools, error) { return Tools{Program: "yt-dlp"}, nil },
			OnOutdated: func() { outdated++ }, OnDownloaded: func() { downloaded++ }}
		if err := client.Download(context.Background(), DownloadRequest{URL: "u"}, func(Event) {}); err != nil {
			t.Fatal(err)
		}
		if outdated != c.outdated || downloaded != c.downloaded {
			t.Errorf("%s: avisos = %d, %d", name, outdated, downloaded)
		}
	}
}
