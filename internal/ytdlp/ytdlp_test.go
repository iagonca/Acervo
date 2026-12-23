package ytdlp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/process"
)

func fakeClient(result process.Result) (Client, *process.FakeRunner) {
	runner := &process.FakeRunner{Handler: func(process.Command) (process.Result, error) { return result, nil }}
	return Client{Runner: runner, Tools: func() (Tools, error) {
		return Tools{Program: "yt-dlp", Deno: `C:\ferramentas do app\deno.exe`, FFmpegDir: "/ffmpeg"}, nil
	}}, runner
}

func TestClassify(t *testing.T) {
	cases := map[string]Kind{
		"[youtube] x: Sign in to confirm you’re not a bot. This helps protect our community": Blocked,
		"[youtube] x: Sign in to confirm you're not a bot":                                   Blocked,
		// Começa como um vídeo removido, mas é só o limite de acessos.
		"[youtube] x: Video unavailable. This content isn't available, try again later. The current session has been rate-limited by YouTube for up to an hour": Blocked,
		"Unable to download API page: HTTP Error 429: Too Many Requests":                                                                                        Blocked,
		"[youtube] x: This video is unavailable":                             Permanent,
		"[youtube] x: Video unavailable. This video has been removed":        Permanent,
		"[youtube] x: Private video. Sign in if you've been granted access":  Permanent,
		"[youtube] x: Premieres in 2 hours":                                  Transient,
		"Unable to download video data: HTTP Error 403: Forbidden":           Transient,
		"[youtube] x: Requested format is not available. Use --list-formats": Transient,
	}
	for message, want := range cases {
		if got := Classify(message); got != want {
			t.Errorf("Classify(%q) = %v, esperado %v", message, got, want)
		}
	}
}

func TestEveryCallIsolatesConfigurationAndSeparatesTheLink(t *testing.T) {
	t.Setenv("ACERVO_TEST_SECRET", "segredo")
	client, runner := fakeClient(process.Result{Stdout: []byte(`{"id":"x","title":"T","entries":[{"id":"a"}],"filepath":"/f.mp4"}`)})
	ctx := context.Background()
	client.ListPlaylist(ctx, "-link")
	client.FetchVideo(ctx, "-link")
	client.DownloadFile(ctx, FileRequest{URL: "-link"})
	if len(runner.Calls()) != 3 {
		t.Fatalf("chamadas = %d", len(runner.Calls()))
	}
	for _, call := range runner.Calls() {
		if !slices.Contains(call.Args, "--ignore-config") || !slices.Contains(call.Args, "--no-plugin-dirs") {
			t.Errorf("sem isolamento: %v", call.Args)
		}
		if n := len(call.Args); call.Args[n-2] != "--" || call.Args[n-1] != "-link" {
			t.Errorf("link fora do lugar: %v", call.Args)
		}
		if !slices.Contains(call.Args, `deno:C:\ferramentas do app\deno.exe`) {
			t.Errorf("sem o Deno do app: %v", call.Args)
		}
		if !call.OnlyEnv || strings.Contains(strings.Join(call.Env, " "), "segredo") {
			t.Error("o ambiente do app vazou para o yt-dlp")
		}
	}
}

func TestListPlaylistSkipsEmptyEntriesAndKeepsTheDeclaredTotal(t *testing.T) {
	client, _ := fakeClient(process.Result{ExitCode: 1, Stdout: []byte(
		`{"title":"P","uploader":"Canal","playlist_count":3,"entries":[{"id":"a","title":"A"},null,{"id":"../../settings?x=","title":"X"},{"id":"b","title":null}]}`)})
	playlist, err := client.ListPlaylist(context.Background(), "u")
	if err != nil {
		t.Fatal(err)
	}
	if playlist.Declared != 3 || playlist.Channel != "Canal" || !slices.Equal(playlist.Entries, []Entry{{"a", "A"}, {"b", ""}}) {
		t.Fatalf("playlist = %+v", playlist)
	}
}

func TestFailuresCarryTheMessageAndTheKind(t *testing.T) {
	for _, stdout := range []string{"null\n", "", `{"entries":[]}`} {
		client, _ := fakeClient(process.Result{ExitCode: 1, Stdout: []byte(stdout),
			Stderr: []byte("aviso\nERROR: [youtube] x: Sign in to confirm you’re not a bot\n")})
		_, err := client.ListPlaylist(context.Background(), "u")
		var failure *Error
		if !errors.As(err, &failure) || failure.Kind != Blocked || strings.HasPrefix(failure.Message, "ERROR") {
			t.Fatalf("stdout %q: erro = %#v", stdout, err)
		}
	}
}

func TestDownloadWithoutAnMP4IsAnError(t *testing.T) {
	for _, stdout := range []string{"", `{"filepath":"/tmp/0001 - A.webm"}`} {
		client, _ := fakeClient(process.Result{Stdout: []byte(stdout)})
		if _, err := client.DownloadFile(context.Background(), FileRequest{URL: "u"}); !errors.Is(err, ErrNoFile) {
			t.Fatalf("stdout %q: erro = %v", stdout, err)
		}
	}
}

func TestFailuresOfAnOldYtDlpAreReported(t *testing.T) {
	for message, want := range map[string]int{
		"ERROR: [youtube] x: nsig extraction failed; please report this issue on  https://github.com/yt-dlp/yt-dlp/issues , filling out the appropriate issue template. Confirm you are on the latest version using  yt-dlp -U": 1,
		"ERROR: Unable to download video data: HTTP Error 403: Forbidden": 1,
		"ERROR: [youtube] x: Private video":                               0,
		"ERROR: [youtube] x: Sign in to confirm you're not a bot":         0,
	} {
		client, _ := fakeClient(process.Result{ExitCode: 1, Stderr: []byte(message)})
		calls := 0
		client.OnOutdated = func() { calls++ }
		client.FetchVideo(context.Background(), "https://youtu.be/x")
		if calls != want {
			t.Errorf("%q avisou %d vezes", message, calls)
		}
	}
}
