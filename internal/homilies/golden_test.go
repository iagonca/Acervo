package homilies

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/iagonca/Acervo/internal/ytdlp"
)

// O serviço de homilias era em Python. testdata/golden.json guarda o que ele
// produziu numa série de cenários aleatórios: operações pedidas, estado,
// arquivos, relatórios e respostas para as telas. Estas regras mexem num
// acervo que já existe, e precisam continuar chegando ao mesmo resultado.
//
// Nos cenários 1, 6, 23 e 35 o resultado esperado já incorpora as mudanças
// do ponto de partida: lista completa, preservação de arquivos identificados
// e recuperação dos vídeos marcados por uma escolha anterior.
//
// ACERVO_GOLDEN aponta para outro arquivo no mesmo formato.

type goldenVideo struct {
	Title         string
	Date          string
	FetchError    string `json:"fetch_error"`
	DownloadError string `json:"download_error"`
	Empty         bool
}

type goldenCase struct {
	Files   []string
	Listing struct {
		Entries  []ytdlp.Entry
		Declared int
		Error    string
	}
	Videos    map[string]goldenVideo
	State     json.RawMessage
	StateName string `json:"state_name"`
	Config    map[string]any
	Ops       [][]string
	Expected  struct {
		Results []struct {
			Code  int
			Error string
			JSON  map[string]any
		}
		Status, Library, Config, State map[string]any
		Files                          []string
		Reports                        map[string]string
	}
}

// goldenYouTube responde como o YouTube simulado que gerou os resultados.
type goldenYouTube struct{ *goldenCase }

func goldenError(message string) error {
	return &ytdlp.Error{Message: message, Kind: ytdlp.Classify(message)}
}

func (y goldenYouTube) ListPlaylist(context.Context, string) (ytdlp.Playlist, error) {
	if y.Listing.Error != "" {
		return ytdlp.Playlist{}, goldenError(y.Listing.Error)
	}
	return ytdlp.Playlist{Title: "P", Channel: "C", Declared: y.Listing.Declared, Entries: y.Listing.Entries}, nil
}

func (y goldenYouTube) FetchVideo(_ context.Context, url string) (ytdlp.Video, error) {
	video := y.Videos[strings.TrimPrefix(url, watchURL(""))]
	if video.FetchError != "" {
		return ytdlp.Video{}, goldenError(video.FetchError)
	}
	return ytdlp.Video{Title: video.Title, UploadDate: video.Date}, nil
}

func (y goldenYouTube) DownloadFile(_ context.Context, request ytdlp.FileRequest) (string, error) {
	video := y.Videos[strings.TrimPrefix(request.URL, watchURL(""))]
	if video.DownloadError != "" {
		return "", goldenError(video.DownloadError)
	}
	content := []byte("video")
	if video.Empty {
		content = nil
	}
	name := strings.NewReplacer("%(title)s", video.Title, "%(ext)s", "mp4").Replace(request.Template)
	path := filepath.Join(request.Directory, name)
	return path, os.WriteFile(path, content, 0o644)
}

var rootedPath = regexp.MustCompile(`<ROOT>[^"\n]*`)

func readGolden(t *testing.T) (golden struct {
	Cases   []goldenCase
	Liturgy map[string]string
	Names   map[string][]string
}) {
	t.Helper()
	path := os.Getenv("ACERVO_GOLDEN")
	if path == "" {
		path = "testdata/golden.json"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// O Python dava um vídeo privado por perdido, e o app espera a publicação
	// (ver TestScheduledVideoIsDownloadedAfterItIsPublished). Aqui ele vira um
	// vídeo fora do ar, que os dois tratam igual.
	data = bytes.ReplaceAll(data, []byte("Private video. Sign in"), []byte("Video unavailable"))
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	return golden
}

func TestGoldenNamesAndLiturgy(t *testing.T) {
	golden := readGolden(t)
	for title, want := range golden.Liturgy {
		if got := readableLiturgicalDay(title); got != want {
			t.Errorf("dia litúrgico de %q = %q, esperado %q", title, got, want)
		}
	}
	for name, want := range golden.Names {
		number, title, ok := parseFileName(name)
		if ok != (want != nil) || ok && (number.String() != want[0] || title != want[1]) {
			t.Errorf("nome %q = %v %q %v, esperado %q", name, number, title, ok, want)
		}
	}
}

func TestGoldenScenarios(t *testing.T) {
	golden := readGolden(t)
	failures := 0
	for index := range golden.Cases {
		if differences := runGolden(t, &golden.Cases[index]); len(differences) > 0 {
			t.Errorf("cenário %d %v:\n  %s", index, golden.Cases[index].Ops, strings.Join(differences, "\n  "))
			if failures++; failures == 5 {
				t.Fatal("parando no quinto cenário diferente")
			}
		}
	}
	t.Logf("%d cenários", len(golden.Cases))
}

func runGolden(t *testing.T, golden *goldenCase) (differences []string) {
	t.Helper()
	root := t.TempDir()
	destination, data := filepath.Join(root, "dest"), filepath.Join(root, "data")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(os.Mkdir(destination, 0o755))
	check(os.Mkdir(data, 0o755))
	for _, name := range golden.Files {
		check(os.WriteFile(filepath.Join(destination, name), []byte("xxxxxxx"), 0o644))
	}
	if string(golden.State) != "null" {
		check(os.WriteFile(filepath.Join(data, golden.StateName), golden.State, 0o644))
	}
	golden.Config["destination_dir"], golden.Config["data_dir"] = destination, data
	config, err := json.Marshal(golden.Config)
	check(err)
	configFile := filepath.Join(root, "config.json")
	check(os.WriteFile(configFile, config, 0o644))

	compare := func(what string, got, want any) {
		got, want = normalize(got, root), normalize(want, root)
		if !reflect.DeepEqual(got, want) {
			gotText, _ := json.Marshal(got)
			wantText, _ := json.Marshal(want)
			differences = append(differences, what+"\n    Go:     "+string(gotText)+"\n    Python: "+string(wantText))
		}
	}

	service := New(goldenYouTube{golden}, configFile, data)
	for i, operation := range golden.Ops {
		want := golden.Expected.Results[i]
		got, err := runOperation(service, operation)
		wantError := want.Error
		if message, failed := want.JSON["error"].(string); failed {
			wantError = message
		}
		message := ""
		if err != nil {
			message = err.Error()
		}
		compare(strings.Join(operation, " ")+" (erro)", message, wantError)
		if err == nil && got != nil {
			compare(strings.Join(operation, " "), got, want.JSON)
		}
	}

	status, err := service.Status()
	check(err)
	// A versão agora é do app inteiro.
	delete(golden.Expected.Status, "version")
	delete(golden.Expected.Status, "ytdlp_version")
	compare("status", status, golden.Expected.Status)
	library, err := service.Library()
	check(err)
	sortSameNumber(golden.Expected.Library)
	addLiturgicalDays(golden.Expected.Library)
	compare("biblioteca", library, golden.Expected.Library)

	entries, err := os.ReadDir(destination)
	check(err)
	var files []string
	for _, entry := range entries {
		files = append(files, entry.Name())
	}
	slices.Sort(golden.Expected.Files)
	compare("arquivos", files, golden.Expected.Files)
	// O yt-dlp agora é atualizado pelo app, e não pela sincronização.
	delete(golden.Expected.Config, "ytdlp_update_days")
	delete(golden.Expected.State, "last_ytdlp_update")
	compare("configuração", readJSON(t, configFile), golden.Expected.Config)
	if golden.Expected.State != nil {
		compare("estado", readJSON(t, filepath.Join(data, "state.json")), golden.Expected.State)
	}
	for name, want := range golden.Expected.Reports {
		content, err := os.ReadFile(filepath.Join(destination, name))
		check(err)
		compare(name, string(content), errorDetail.ReplaceAllString(want, "$1$3$2"))
	}
	return differences
}

// errorDetail são as mensagens de erro que o Python punha nos relatórios e o
// app não põe mais.
var errorDetail = regexp.MustCompile(`(?s)(não foi concluída\.\n\n)  .*?\n\n(As homilias já)|(?:(não foi concluída</h2>)<p>.*?</p>)| · <code>.*?</code>`)

// sortSameNumber põe em ordem alfabética os arquivos de mesmo número. O
// Python os deixava na ordem em que o disco os devolvesse.
func sortSameNumber(library map[string]any) {
	items, _ := library["items"].([]any)
	slices.SortStableFunc(items, func(a, b any) int {
		first, second := a.(map[string]any), b.(map[string]any)
		if first["status"] != ItemDownloaded || second["status"] != ItemDownloaded || first["number"] != second["number"] {
			return 0
		}
		return strings.Compare(first["file_name"].(string), second["file_name"].(string))
	})
}

// addLiturgicalDays completa o dia litúrgico. O Python só o informava para
// parte das situações, e o app o mostra em todas.
func addLiturgicalDays(library map[string]any) {
	items, _ := library["items"].([]any)
	for _, item := range items {
		item := item.(map[string]any)
		title, _ := item["title"].(string)
		item["liturgical_day"] = readableLiturgicalDay(title)
	}
}

func runOperation(service *Service, operation []string) (any, error) {
	ctx := context.Background()
	arguments := slices.DeleteFunc(slices.Clone(operation[1:]), func(a string) bool { return a == "--" })
	switch operation[0] {
	case "sync":
		return nil, syncError(service.Sync(ctx, nil))
	case "download-now":
		return nil, syncError(service.Sync(ctx, arguments))
	case "ignore":
		return nil, service.Ignore(arguments[0])
	case "unignore":
		return nil, service.Unignore(arguments[0])
	case "retry":
		return nil, service.Retry(arguments[0])
	case "manual-number":
		if arguments[0] == "--remove" {
			return nil, service.SetManualNumber(arguments[1], "")
		}
		return nil, service.SetManualNumber(arguments[0], arguments[1])
	case "set-playlist":
		change, err := service.SetPlaylist(arguments[0])
		return map[string]any{"playlist_url": change.PlaylistURL, "changed": change.Changed, "needs_anchor": change.NeedsAnchor}, err
	case "check-playlist":
		info, err := service.CheckPlaylist(ctx, arguments[0])
		return map[string]any{"url": info.URL, "title": info.Title, "channel": info.Channel, "total": info.Total, "recent": info.Recent}, err
	case "anchor-options":
		options, err := service.AnchorOptions(ctx)
		return map[string]any{"options": options.Options, "highest": map[string]string{
			"number": options.HighestNumber, "file_name": options.HighestFileName}}, err
	case "anchor":
		result, err := service.Anchor(ctx, strings.TrimPrefix(arguments[1], "--video="))
		return map[string]any{"marked": result.Marked, "anchor": result.Anchor, "anchor_number": result.AnchorNumber}, err
	}
	return nil, errors.New("operação desconhecida: " + operation[0])
}

// syncError ignora a falha relatada: ela aparece nos relatórios comparados.
func syncError(_ *Result, err error) error { return err }

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

var (
	isoTime      = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d`)
	readableTime = regexp.MustCompile(`\d\d/\d\d/\d{4} às \d\d:\d\d`)
	duration     = regexp.MustCompile(` · [\d.]+s</p>`)
)

// normalize tira o que muda de uma execução para outra e o que os dois lados
// representam de formas equivalentes: campo ausente, null, vazio ou zero.
func normalize(value any, root string) any {
	switch value := value.(type) {
	case string:
		value = strings.ReplaceAll(value, root, "<ROOT>")
		// Os resultados de referência usam as barras do Linux.
		value = rootedPath.ReplaceAllStringFunc(value, filepath.ToSlash)
		value = isoTime.ReplaceAllString(value, "<T>")
		value = readableTime.ReplaceAllString(value, "<T>")
		if value = duration.ReplaceAllString(value, " · <D></p>"); value == "" {
			return nil
		}
		return value
	case float64:
		if value == 0 {
			return nil
		}
		return value
	case bool:
		if !value {
			return nil
		}
		return value
	case nil:
		return nil
	case map[string]any:
		result := map[string]any{}
		for key, item := range value {
			if item = normalize(item, root); item != nil {
				result[key] = item
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	case []any:
		var result []any
		for _, item := range value {
			result = append(result, normalize(item, root))
		}
		// O Python guardava pendentes e ignorados na ordem de chegada; o Go
		// usa a ordem do ID. A ordem dos arquivos vem do número.
		slices.SortStableFunc(result, func(a, b any) int { return strings.Compare(unorderedKey(a), unorderedKey(b)) })
		if len(result) == 0 {
			return nil
		}
		return result
	}
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	var generic any
	if err := json.Unmarshal(data, &generic); err != nil {
		panic(err)
	}
	return normalize(generic, root)
}

func unorderedKey(value any) string {
	item, _ := value.(map[string]any)
	switch item["status"] {
	case ItemPending, ItemIgnored, ItemUnavailable:
		id, _ := item["id"].(string)
		status, _ := item["status"].(string)
		return status + id
	}
	return ""
}
