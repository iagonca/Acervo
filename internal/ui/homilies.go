package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iagonca/Acervo/internal/homilies"
	homiliesmodule "github.com/iagonca/Acervo/internal/modules/homilies"
)

// youtubeTimeout é o limite das consultas que vão ao YouTube (a listagem
// da playlist inteira leva uns 15 segundos).
const youtubeTimeout = 2 * time.Minute

func (a *App) homiliesRoutes() {
	s := a.Server
	s.Handle("GET /homilies", a.setupGate(a.libraryPage))
	s.Handle("GET /partials/homilies/library", a.libraryTable)
	s.Handle("GET /partials/homilies/library/results", a.libraryResults)
	s.Handle("GET /partials/homilies/banner", a.syncBanner)
	s.Handle("POST /homilies/sync", a.startSync)
	s.Handle("POST /homilies/sync/cancel", a.cancelSync)
	s.Handle("POST /homilies/rebuild", a.rebuild)
	s.Handle("POST /homilies/items/{id}/{action}", a.itemAction)

	s.Handle("GET /homilies/source", a.setupGate(a.sourcePage))
	s.Handle("POST /homilies/playlist/check", a.checkPlaylist)
	s.Handle("POST /homilies/playlist", a.savePlaylist)
	s.Handle("POST /homilies/destination", a.saveDestination)

	s.Handle("GET /homilies/anchor", a.setupGate(a.anchorPage))
	s.Handle("GET /partials/homilies/anchor-options", a.anchorOptions)
	s.Handle("POST /homilies/anchor", a.anchor)

	s.Handle("GET /homilies/log", a.setupGate(a.logPage))
	s.Handle("GET /partials/homilies/log", a.logPartial)
}

// -- biblioteca -------------------------------------------------------------

// libraryPageSize é quantas linhas a tabela mostra por vez. Com milhares de
// homilias, a tabela inteira deixava o navegador travado.
const libraryPageSize = 100

type libraryData struct {
	// Items é só a página atual, já filtrada.
	Items  []homilies.LibraryItem
	Gaps   []homilies.Gap
	Counts map[string]int
	Filter string
	Query  string
	Page   int
	Pages  int
	// Previous e Next são as páginas vizinhas, ou 0 se não houver.
	Previous int
	Next     int
	Matching int
	Total    int
	Snapshot homiliesmodule.Snapshot
	Error    string
}

// libraryCache guarda a última biblioteca lida. Cada leitura varre a pasta
// do OneDrive, então a busca e a troca de página usam a cópia; abrir a página, o aviso library-changed (que vem depois de
// cada ação) e uma sincronização terminada depois da leitura leem de novo.
type libraryCache struct {
	mu      sync.Mutex
	library *homilies.Library
	// syncedAt é o fim da última sincronização quando a cópia foi lida.
	syncedAt time.Time
}

func (c *libraryCache) get() (*homilies.Library, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.library, c.syncedAt
}

func (c *libraryCache) set(library *homilies.Library, syncedAt time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.library, c.syncedAt = library, syncedAt
}

// lastSyncEnd é o fim da última sincronização do snapshot, ou zero.
func lastSyncEnd(snapshot homiliesmodule.Snapshot) time.Time {
	if snapshot.LastRun == nil {
		return time.Time{}
	}
	return snapshot.LastRun.Finished
}

// loadLibrary lê a biblioteca, ou usa a cópia se fresh for falso,
// houver uma e nenhuma sincronização tiver terminado depois dela.
func (a *App) loadLibrary(fresh bool, snapshot homiliesmodule.Snapshot) (*homilies.Library, error) {
	syncedAt := lastSyncEnd(snapshot)
	if !fresh {
		if library, cachedAt := a.library.get(); library != nil && cachedAt.Equal(syncedAt) {
			return library, nil
		}
	}
	library, err := a.Homilies.Library()
	if err != nil {
		return nil, err
	}
	library.Items = orderLibrary(library.Items)
	a.library.set(&library, syncedAt)
	return &library, nil
}

// matchesLibrary diz se o item passa no filtro de situação e na busca, que
// procura no que a linha mostra: número, título, dia, data, tamanho,
// situação e erro.
func matchesLibrary(item homilies.LibraryItem, status, query string) bool {
	if status != "" && item.Status != status {
		return false
	}
	if query == "" {
		return true
	}
	fields := []string{item.Number, item.Title, item.ID, item.LiturgicalDay, item.Error,
		formatUploadDate(item.UploadDate), formatBytes(item.Size), itemStatusLabel(item.Status)}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), query) {
			return true
		}
	}
	return false
}

// orderLibrary põe primeiro o que pede atenção (pendentes, não baixados,
// fora do ar, ignorados) e depois os arquivos, do mais novo para o mais
// antigo. Eles chegam em ordem crescente de número.
func orderLibrary(items []homilies.LibraryItem) []homilies.LibraryItem {
	weight := map[string]int{
		homilies.ItemPending: 0, homilies.ItemNotDownloaded: 1,
		homilies.ItemUnavailable: 2, homilies.ItemIgnored: 3,
	}
	var attention, files []homilies.LibraryItem
	for _, item := range items {
		if item.Status == homilies.ItemDownloaded {
			files = append(files, item)
		} else {
			attention = append(attention, item)
		}
	}
	sort.SliceStable(attention, func(i, j int) bool {
		if weight[attention[i].Status] != weight[attention[j].Status] {
			return weight[attention[i].Status] < weight[attention[j].Status]
		}
		return attention[i].Position < attention[j].Position
	})
	slices.Reverse(files)
	return append(attention, files...)
}

func (a *App) libraryData(r *http.Request, fresh bool) libraryData {
	query := r.URL.Query()
	data := libraryData{
		Filter:   query.Get("status"),
		Query:    strings.TrimSpace(query.Get("q")),
		Snapshot: a.Homilies.Snapshot(),
	}
	library, err := a.loadLibrary(fresh, data.Snapshot)
	if err != nil {
		data.Error = friendlyError(err)
		return data
	}
	data.Gaps, data.Counts, data.Total = library.Gaps, library.Counts, len(library.Items)

	needle := strings.ToLower(data.Query)
	var matching []homilies.LibraryItem
	for _, item := range library.Items {
		if matchesLibrary(item, data.Filter, needle) {
			matching = append(matching, item)
		}
	}
	data.Matching = len(matching)
	data.Pages = max(1, (len(matching)+libraryPageSize-1)/libraryPageSize)
	page, _ := strconv.Atoi(query.Get("page"))
	data.Page = min(max(page, 1), data.Pages)
	if data.Page > 1 {
		data.Previous = data.Page - 1
	}
	if data.Page < data.Pages {
		data.Next = data.Page + 1
	}
	start := (data.Page - 1) * libraryPageSize
	data.Items = matching[start:min(start+libraryPageSize, len(matching))]
	return data
}

func (a *App) libraryPage(w http.ResponseWriter, r *http.Request) {
	a.page(w, "homilies", "Homilias", "homilies", a.libraryData(r, true))
}

// libraryTable recarrega a biblioteca inteira depois de uma ação.
func (a *App) libraryTable(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "library", a.libraryData(r, true))
}

// libraryResults troca só a tabela, na busca e na troca de página.
func (a *App) libraryResults(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "library-results", a.libraryData(r, false))
}

func (a *App) syncBanner(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "sync-banner", a.Homilies.Snapshot())
}

// libraryChanged pede à página que recarregue a tabela.
func libraryChanged(w http.ResponseWriter) {
	w.Header().Set("HX-Trigger", "library-changed")
}

func (a *App) startSync(w http.ResponseWriter, r *http.Request) {
	if err := a.Homilies.StartSync(context.WithoutCancel(r.Context()), false, nil); err != nil {
		a.fail(w, r, err)
		return
	}
	a.notice(w, "Sincronização iniciada. O andamento aparece em Início e em Registro.")
}

func (a *App) cancelSync(w http.ResponseWriter, r *http.Request) {
	a.Homilies.CancelSync()
	a.notice(w, "Sincronização interrompida.")
}

func (a *App) rebuild(w http.ResponseWriter, r *http.Request) {
	recovered, err := a.Homilies.Rebuild(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	libraryChanged(w)
	a.notice(w, "Pasta relida: "+formatCount(recovered, "arquivo reconhecido", "arquivos reconhecidos")+".")
}

// itemAction executa as ações de uma linha da biblioteca.
func (a *App) itemAction(w http.ResponseWriter, r *http.Request) {
	id, action := r.PathValue("id"), r.PathValue("action")
	var err error
	var message string
	switch action {
	case "retry":
		err, message = a.Homilies.Retry(id), "As tentativas foram zeradas; ele entra na próxima sincronização."
	case "ignore":
		err, message = a.Homilies.Ignore(id), "Esse vídeo não será mais baixado."
	case "unignore":
		err, message = a.Homilies.Unignore(id), "Esse vídeo volta a ser considerado."
	case "download":
		err = a.Homilies.StartSync(context.WithoutCancel(r.Context()), false, []string{id})
		message = "Download iniciado. Ele recebe o próximo número, a não ser que tenha um número fixo."
	case "number":
		number := formValue(r, "number")
		err = a.Homilies.SetManualNumber(id, number)
		message = "Número fixo salvo: " + number
		if number == "" {
			message = "Número fixo removido."
		}
	default:
		err = errors.New("ação desconhecida")
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	libraryChanged(w)
	a.notice(w, message)
}

// -- fonte (playlist e pasta) ------------------------------------------------

type sourceData struct {
	PlaylistURL    string
	DestinationDir string
	// Next é para onde ir depois de salvar (usado pelo assistente).
	Next string
}

func (a *App) sourceData() sourceData {
	data := sourceData{}
	if status := a.Homilies.Snapshot().Status; status != nil {
		data.PlaylistURL, data.DestinationDir = status.PlaylistURL, status.DestinationDir
	}
	return data
}

func (a *App) sourcePage(w http.ResponseWriter, r *http.Request) {
	a.page(w, "homilies-source", "Fonte das homilias", "homilies", a.sourceData())
}

func (a *App) checkPlaylist(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), youtubeTimeout)
	defer cancel()
	info, err := a.Homilies.CheckPlaylist(ctx, formValue(r, "playlist_url"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.render.partial(w, "playlist-info", info)
}

func (a *App) savePlaylist(w http.ResponseWriter, r *http.Request) {
	change, err := a.Homilies.SetPlaylist(formValue(r, "playlist_url"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	next := formValue(r, "next")
	switch {
	case change.NeedsAnchor:
		redirect(w, r, "/homilies/anchor?changed=1&next="+url.QueryEscape(next))
	case next != "":
		redirect(w, r, next)
	case change.Changed:
		a.notice(w, "Playlist salva.")
	default:
		a.notice(w, "Essa já era a playlist em uso.")
	}
}

func (a *App) saveDestination(w http.ResponseWriter, r *http.Request) {
	if err := a.Homilies.SetDestination(formValue(r, "destination_dir")); err != nil {
		a.fail(w, r, err)
		return
	}
	if next := formValue(r, "next"); next != "" {
		redirect(w, r, next)
		return
	}
	a.notice(w, "Pasta das homilias salva.")
}

// -- ancoragem ---------------------------------------------------------------

type anchorData struct {
	Changed bool
	Next    string
}

func (a *App) anchorPage(w http.ResponseWriter, r *http.Request) {
	a.page(w, "homilies-anchor", "Ponto de partida", "homilies", anchorData{
		Changed: r.URL.Query().Get("changed") == "1",
		Next:    r.URL.Query().Get("next"),
	})
}

func (a *App) anchorOptions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), youtubeTimeout)
	defer cancel()
	options, err := a.Homilies.AnchorOptions(ctx)
	if err != nil {
		a.flash(w, "error", friendlyError(err))
		return
	}
	a.render.partial(w, "anchor-options", map[string]any{"Options": options, "Next": r.URL.Query().Get("next")})
}

func (a *App) anchor(w http.ResponseWriter, r *http.Request) {
	video := formValue(r, "video")
	if video == "" {
		a.fail(w, r, errors.New("escolha qual entrada corresponde ao arquivo de maior número"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), youtubeTimeout)
	defer cancel()
	before, err := strconv.Atoi(formValue(r, "before"))
	if err != nil || before < 0 || formValue(r, "file") == "" {
		a.fail(w, r, errors.New("reabra o ponto de partida e escolha a homilia pelo título"))
		return
	}
	result, err := a.Homilies.Anchor(ctx, video, formValue(r, "file"), before)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.Log(fmt.Sprintf("ancoragem: %d vídeos marcados a partir do nº %s", result.Marked, result.AnchorNumber))
	next := formValue(r, "next")
	if next == "" {
		next = "/homilies"
	}
	redirect(w, r, next)
}

// -- registro ---------------------------------------------------------------

func (a *App) logPage(w http.ResponseWriter, r *http.Request) {
	a.page(w, "homilies-log", "Registro da sincronização", "homilies", a.Homilies.Snapshot())
}

func (a *App) logPartial(w http.ResponseWriter, r *http.Request) {
	a.render.partial(w, "sync-log", a.Homilies.Snapshot())
}
