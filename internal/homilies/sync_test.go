package homilies

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/ytdlp"
)

// Estes testes cobrem o que o app faz diferente do antigo serviço em Python.
// O resto está em golden_test.go.

type fakeYouTube struct {
	entries  []ytdlp.Entry
	failures map[string]string
	// onDownload roda antes de cada download.
	onDownload func(videoID string)
	fetched    []string
}

func (f *fakeYouTube) ListPlaylist(context.Context, string) (ytdlp.Playlist, error) {
	return ytdlp.Playlist{Declared: len(f.entries), Entries: f.entries}, nil
}

func (f *fakeYouTube) FetchVideo(_ context.Context, url string) (ytdlp.Video, error) {
	videoID := strings.TrimPrefix(url, watchURL(""))
	f.fetched = append(f.fetched, videoID)
	if message := f.failures[videoID]; message != "" {
		return ytdlp.Video{}, goldenError(message)
	}
	return ytdlp.Video{Title: "Título " + videoID, UploadDate: "20261222"}, nil
}

func (f *fakeYouTube) DownloadFile(ctx context.Context, request ytdlp.FileRequest) (string, error) {
	videoID := strings.TrimPrefix(request.URL, watchURL(""))
	if f.onDownload != nil {
		f.onDownload(videoID)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	path := filepath.Join(request.Directory, strings.NewReplacer("%(title)s", "Título "+videoID, "%(ext)s", "mp4").Replace(request.Template))
	return path, os.WriteFile(path, []byte("video"), 0o644)
}

func newTestService(t *testing.T, youtube YouTube, files ...string) (*Service, Config) {
	t.Helper()
	root := t.TempDir()
	config := defaultConfig()
	config.DestinationDir = filepath.Join(root, "Homilias")
	config.DataDir = filepath.Join(root, "data")
	config.StagingDir = filepath.Join(root, "staging")
	if err := os.MkdirAll(config.DestinationDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(config.DestinationDir, name), []byte("antigo"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	service := New(youtube, filepath.Join(root, "config.json"), config.DataDir)
	if err := service.saveConfig(config); err != nil {
		t.Fatal(err)
	}
	return service, config
}

func mustState(t *testing.T, config Config) *state {
	t.Helper()
	current, err := readState(config.stateFile())
	if err != nil {
		t.Fatal(err)
	}
	return current
}

func videos(files []string) []string {
	return slices.DeleteFunc(files, func(name string) bool { return filepath.Ext(name) != ".mp4" })
}

func listDirectory(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestBlockedByYouTubeStopsWithoutSpendingAttempts(t *testing.T) {
	for _, message := range []string{
		"[youtube] b: Sign in to confirm you’re not a bot",
		"[youtube] b: Video unavailable. This content isn't available, try again later. The current session has been rate-limited by YouTube for up to an hour",
	} {
		youtube := &fakeYouTube{entries: []ytdlp.Entry{{ID: "c"}, {ID: "b"}, {ID: "a"}}, failures: map[string]string{"b": message}}
		service, config := newTestService(t, youtube)
		result, err := service.Sync(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.Fatal != blockedMessage || len(result.Downloaded) != 1 {
			t.Fatalf("resultado = %+v", result)
		}
		if !slices.Equal(youtube.fetched, []string{"a", "b"}) {
			t.Fatalf("insistiu depois do bloqueio: %v", youtube.fetched)
		}
		current := mustState(t, config)
		if len(current.Pending) != 0 || len(current.Unavailable) != 0 || len(current.Downloaded) != 1 {
			t.Fatalf("estado = %+v", current)
		}
	}
}

func TestInterruptionIsNotAFailure(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	reason := errors.New("a pessoa parou")
	youtube := &fakeYouTube{entries: []ytdlp.Entry{{ID: "b"}, {ID: "a"}}, onDownload: func(videoID string) {
		if videoID == "b" {
			cancel(reason)
		}
	}}
	service, config := newTestService(t, youtube)
	if _, err := service.Sync(ctx, nil); !errors.Is(err, reason) {
		t.Fatalf("erro = %v", err)
	}
	current := mustState(t, config)
	if len(current.Downloaded) != 1 || len(current.Pending) != 0 || current.LastRun != "" {
		t.Fatalf("estado = %+v", current)
	}
	if files := listDirectory(t, config.DestinationDir); !slices.Equal(files, []string{"0001 - Título a.mp4"}) {
		t.Fatalf("arquivos = %v", files)
	}
}

func TestCancelAfterTheWorkIsDoneStillReports(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	service, config := newTestService(t, &fakeYouTube{})
	service.Log = func(message string) {
		if message == "Nada novo." {
			cancel()
		}
	}
	if _, err := service.Sync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil || mustState(t, config).LastRun == "" {
		t.Fatal("a sincronização concluída não foi registrada")
	}
}

func TestMissingFolderDoesNotRestartTheNumbering(t *testing.T) {
	youtube := &fakeYouTube{entries: []ytdlp.Entry{{ID: "b"}, {ID: "a"}}}
	service, config := newTestService(t, youtube)
	current := newState()
	current.Downloaded["a"] = downloadRecord{Number: "1600"}
	if err := service.saveState(config, current); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(config.DestinationDir); err != nil {
		t.Fatal(err)
	}
	result, err := service.Sync(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Fatal, "OneDrive") || len(youtube.fetched) != 0 {
		t.Fatalf("resultado = %+v, consultas = %v", result, youtube.fetched)
	}
	if _, err := os.Stat(config.DestinationDir); err == nil {
		t.Fatal("a pasta que sumiu foi recriada")
	}
}

func TestVideoListedTwiceIsDownloadedOnce(t *testing.T) {
	entries := []ytdlp.Entry{{ID: "a"}, {ID: "b"}, {ID: "a"}}
	for _, forced := range [][]string{nil, {"a"}, {"a", "a", "fora"}} {
		service, config := newTestService(t, &fakeYouTube{entries: entries})
		if _, err := service.Sync(context.Background(), forced); err != nil {
			t.Fatal(err)
		}
		want := 2
		if len(forced) == 3 {
			want = 3
		}
		if files := videos(listDirectory(t, config.DestinationDir)); len(files) != want {
			t.Fatalf("forced %v: arquivos = %v", forced, files)
		}
	}
}

func TestDeliverNeverOverwrites(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(t.TempDir(), "0001 - A.mp4")
	existing := filepath.Join(directory, "0001 - A.mp4")
	os.WriteFile(source, []byte("novo"), 0o644)
	os.WriteFile(existing, []byte("antigo"), 0o644)
	if _, err := deliver(source, directory); err == nil {
		t.Fatal("sobrescreveu sem erro")
	}
	if content, _ := os.ReadFile(existing); string(content) != "antigo" {
		t.Fatalf("conteúdo = %q", content)
	}
}

func TestUnreadableStateIsKeptForInspection(t *testing.T) {
	service, config := newTestService(t, &fakeYouTube{})
	os.MkdirAll(config.DataDir, 0o755)
	os.WriteFile(config.stateFile(), []byte(`{"downloaded": {`), 0o644)
	if _, err := service.Status(); err != nil {
		t.Fatal(err)
	}
	if kept, err := os.ReadFile(config.stateFile() + ".corrupt"); err != nil || string(kept) != `{"downloaded": {` {
		t.Fatalf("cópia = %q, %v", kept, err)
	}
}

func TestIncompleteConfigIsReported(t *testing.T) {
	for _, name := range []string{"OneDriveCommercial", "OneDriveConsumer", "OneDrive"} {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	root := t.TempDir()
	service := New(&fakeYouTube{}, filepath.Join(root, "config.json"), filepath.Join(root, "data"))
	if _, err := service.Status(); !errors.Is(err, ErrIncompleteConfig) {
		t.Fatalf("erro = %v", err)
	}
	destination := filepath.Join(root, "Homilias")
	if err := service.SetDestination(destination); err != nil {
		t.Fatal(err)
	}
	if status, err := service.Status(); err != nil || status.DestinationDir != destination || status.NextNumber != "0001" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if err := service.SetDestination("relativa"); err == nil {
		t.Fatal("aceitou caminho relativo")
	}
}

func TestRebuildReadsTheIDsFromTheFiles(t *testing.T) {
	service, config := newTestService(t, &fakeYouTube{}, "0001 - A.mp4", "0002 - B.mp4", "0003 - C.mp4")
	service.ReadVideoID = func(_ context.Context, path string) (string, error) {
		switch filepath.Base(path) {
		case "0001 - A.mp4":
			return videoIDFromProbe([]byte(`{"format":{"tags":{"title":"A","comment":"https://www.youtube.com/watch?v=abcdefghijk"}}}`))
		case "0002 - B.mp4":
			return videoIDFromProbe([]byte(`{"format":{}}`))
		}
		return "", errors.New("ilegível")
	}
	recovered, err := service.Rebuild(context.Background())
	if err != nil || recovered != 1 {
		t.Fatalf("recuperados = %d, %v", recovered, err)
	}
	if record := mustState(t, config).Downloaded["abcdefghijk"]; record.Number != "0001" || record.FileName != "0001 - A.mp4" {
		t.Fatalf("registro = %+v", record)
	}
}

func TestCorrectAnchorRecoversOlderVideosInBatches(t *testing.T) {
	ctx := context.Background()
	const file = "1650 - Homilia 3af 30 STC - INHABITAÇÃO.mp4"
	yt := &fakeYouTube{}
	for i := 0; i < 58; i++ {
		id := strconv.Itoa(i)
		yt.entries = append(yt.entries, ytdlp.Entry{ID: id, Title: "Homilia " + id})
	}
	yt.entries[0].Title = ""
	yt.entries[56].Title = "Homilia 3af 30 STC - INHABITAÇÃO"
	s, c := newTestService(t, yt, file)
	opts, err := s.AnchorOptions(ctx)
	if err != nil || len(opts.Options) != 58 || opts.Options[56].ID != "56" {
		t.Fatalf("opções: %v %v", opts, err)
	}
	state := newState()
	for _, e := range yt.entries {
		state.Downloaded[e.ID] = downloadRecord{Origin: originAnchor}
	}
	state.Downloaded["54"] = downloadRecord{Origin: originDownload, FileName: "1649 - Outro.mp4"}
	state.Downloaded["57"] = downloadRecord{Origin: originRebuild, FileName: "1648 - Antigo.mp4"}
	state.Ignored["53"] = "ignorado"
	if err := s.saveState(c, state); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		id, file string
		position int
	}{{"0", file, 0}, {"56", file, 55}, {"56", "1651 - Outra.mp4", 56}} {
		if _, err := s.AnchorFromPreview(ctx, x.id, x.file, x.position); err == nil {
			t.Fatal("aceitou opção inválida", x)
		}
	}
	if _, err := s.AnchorFromPreview(ctx, "56", file, 56); err != nil {
		t.Fatal(err)
	}
	_, st, err := s.load()
	if err != nil || st.Downloaded["54"].Origin != originDownload || st.Downloaded["57"].Origin != originRebuild || len(st.CatchUp) != 54 {
		t.Fatalf("estado após correção: %+v, %v", st, err)
	}
	for _, n := range []int{30, 54, 54} {
		if _, err := s.Sync(ctx, nil); err != nil {
			t.Fatal(err)
		}
		if len(yt.fetched) != n {
			t.Fatalf("consultas %v, esperava %d", yt.fetched, n)
		}
	}
	if yt.fetched[0] != "55" || yt.fetched[1] != "52" || yt.fetched[53] != "0" {
		t.Fatal(yt.fetched)
	}
	_, st, err = s.load()
	if err != nil || st.Downloaded["55"].Number != "1651" || len(st.CatchUp) != 0 {
		t.Fatal(st, err)
	}
}

func TestAnchorAcceptsTheSecondCopyOfARepeatedVideo(t *testing.T) {
	yt := &fakeYouTube{entries: []ytdlp.Entry{
		{ID: "new", Title: "Nova"}, {ID: "same", Title: "Igual"}, {ID: "old", Title: "Antiga"}, {ID: "same", Title: "Igual"},
	}}
	const file = "1650 - Igual.mp4"
	s, _ := newTestService(t, yt, file)
	if _, err := s.AnchorFromPreview(context.Background(), "same", file, 3); err != nil {
		t.Fatal(err)
	}
	_, st, err := s.load()
	if err != nil || st.Downloaded["same"].Number == "" || st.isKnown("new") || !st.isKnown("old") {
		t.Fatalf("%+v, %v", st, err)
	}
	if _, err := s.AnchorFromPreview(context.Background(), "same", file, 4); err == nil {
		t.Fatal("aceitou uma posição fora da playlist")
	}
}

func TestScheduledVideoIsDownloadedAfterItIsPublished(t *testing.T) {
	const private = "[youtube] x: Private video. If the owner of this video has granted you access, please sign in."
	ctx := context.Background()
	yt := &fakeYouTube{
		entries:  []ytdlp.Entry{{ID: "tomorrow"}, {ID: "lost", Title: "Perdida pela 1.0.0"}, {ID: "old", Title: "Antiga"}},
		failures: map[string]string{"tomorrow": private},
	}
	s, c := newTestService(t, yt, "1650 - Antiga.mp4")
	st := newState()
	st.Downloaded["old"] = downloadRecord{Number: "1650", Origin: originAnchor}
	st.Unavailable["lost"] = private
	if err := s.saveState(c, st); err != nil {
		t.Fatal(err)
	}
	// Mais vezes que MaxAttempts: esperar a publicação não gasta tentativas.
	for range c.MaxAttempts + 1 {
		if _, err := s.Sync(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	st = mustState(t, c)
	if st.Downloaded["lost"].Number != "1651" || st.isKnown("tomorrow") || len(st.Pending) != 0 {
		t.Fatalf("antes da publicação: %+v", st)
	}
	yt.entries[0].Title, yt.failures = "Homilia de amanhã", nil
	if _, err := s.Sync(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if got := mustState(t, c).Downloaded["tomorrow"].Number; got != "1652" {
		t.Fatalf("depois da publicação: número %q", got)
	}
}

func TestCatchUpDoesNotApproveUnrelatedBatch(t *testing.T) {
	c := defaultConfig()
	c.SafetyLimit = 1
	st := newState()
	st.CatchUp = map[string]bool{"old": true}
	if _, err := selectCandidates([]ytdlp.Entry{{ID: "new1"}, {ID: "new2"}, {ID: "old"}}, st, c); err == nil {
		t.Fatal("novidades não confirmadas passaram do limite")
	}
}
