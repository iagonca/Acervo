package homilies

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/iagonca/Acervo/internal/ytdlp"
)

// listingTolerance é a fração do total declarado abaixo da qual a listagem
// conta como incompleta. Uma versão velha do yt-dlp devolvia 104 de 1648
// vídeos sem acusar erro nenhum.
const listingTolerance = 0.95

// errMissingFolder indica que a pasta das homilias existia e sumiu.
var errMissingFolder = errors.New("A pasta das homilias não foi encontrada")

const blockedMessage = "O YouTube recusou o acesso deste computador por enquanto e pediu para confirmar que não é um robô, " +
	"ou o limite de acessos foi atingido. Nenhuma homilia foi dada como perdida, e o programa tentará de novo na próxima verificação."

// YouTube é o que a sincronização precisa da rede.
type YouTube interface {
	ListPlaylist(ctx context.Context, url string) (ytdlp.Playlist, error)
	FetchVideo(ctx context.Context, url string) (ytdlp.Video, error)
	DownloadFile(ctx context.Context, request ytdlp.FileRequest) (string, error)
}

func timestamp(at time.Time) string { return at.Format("2006-01-02T15:04:05") }

// Sync baixa o que falta e grava os relatórios. forced lista vídeos a baixar
// mesmo fora da janela de recuperação.
//
// O erro só vem quando não há o que relatar: configuração incompleta ou
// interrupção. Uma sincronização que começou e falhou volta em Result.Fatal.
func (s *Service) Sync(ctx context.Context, forced []string) (*Result, error) {
	config, current, err := s.load()
	if err != nil {
		return nil, err
	}
	started := s.now()
	run := &syncRun{service: s, config: config, state: current, result: &Result{}}
	err = run.execute(ctx, forced)
	if err != nil && ctx.Err() != nil {
		// Interrompida pela pessoa ou pelo fechamento do app. O que já foi
		// baixado está gravado, e o que não foi não conta como falha.
		return nil, context.Cause(ctx)
	}
	result := run.result
	if err != nil {
		s.log("ERRO: " + err.Error())
		if isBlocked(err) {
			// O bloqueio pode chegar no meio: o que já foi baixado continua
			// no relatório.
			result.Fatal = blockedMessage
		} else {
			result = &Result{Fatal: err.Error()}
		}
	}
	result.notify = config.WindowsNotifications
	run.summarize(result, err == nil || isBlocked(err))
	result.Finished = s.now()
	if err == nil {
		result.Duration = result.Finished.Sub(started)
	}

	current.LastRun = timestamp(result.Finished)
	if err := s.saveState(config, current); err != nil {
		s.log("ERRO: gravar o estado: " + err.Error())
		if result.Fatal == "" {
			result.Fatal = "Não foi possível gravar o estado: " + err.Error()
		}
	}
	// Gravar os relatórios criaria a pasta que sumiu, agora vazia, e a próxima
	// sincronização recomeçaria a numeração nela.
	if errors.Is(err, errMissingFolder) {
		return result, nil
	}
	if err := writeReports(config.DestinationDir, result); err != nil {
		s.log("AVISO: gravar os relatórios: " + err.Error())
	}
	return result, nil
}

func isBlocked(err error) bool {
	var failure *ytdlp.Error
	return errors.As(err, &failure) && failure.Kind == ytdlp.Blocked
}

// syncRun é uma sincronização em andamento.
type syncRun struct {
	service *Service
	config  Config
	state   *state
	result  *Result
}

func (r *syncRun) log(format string, arguments ...any) {
	r.service.log(fmt.Sprintf(format, arguments...))
}

func (r *syncRun) save() error { return r.service.saveState(r.config, r.state) }

func (r *syncRun) execute(ctx context.Context, forced []string) error {
	if err := r.checkDestination(); err != nil {
		return err
	}
	entries, err := r.service.listPlaylist(ctx, r.config.PlaylistURL)
	if err != nil {
		return err
	}
	r.result.PlaylistTotal = len(entries)
	r.log("Playlist com %d vídeos.", len(entries))
	r.state.recordListing(entries, timestamp(r.service.now()))
	r.state.releasePublished(entries)

	candidates, err := selectCandidates(entries, r.state, r.config)
	if err != nil {
		return err
	}
	for _, videoID := range forced {
		// Pedir para baixar desfaz o "ignorar" e o "fora do ar".
		delete(r.state.Ignored, videoID)
		r.state.release(videoID)
	}
	candidates = includeForced(entries, candidates, r.state, forced)
	if len(candidates) == 0 {
		r.log("Nada novo.")
		return nil
	}
	// O que saiu do ar ou desistiu continua em CatchUp: só há outro lote se este
	// veio cheio.
	if len(candidates) >= r.config.SafetyLimit && len(r.state.CatchUp) > len(candidates) {
		r.log("Recuperação em lotes. Ao terminar este lote, clique em Sincronizar agora para continuar ou aguarde a próxima sincronização.")
	}
	r.log("%d vídeo(s) a baixar.", len(candidates))

	library, err := scanFolder(r.config.DestinationDir)
	if err != nil {
		return err
	}
	numbers := &numberer{next: library.nextNumber(), manual: r.config.ManualNumbers}
	for _, entry := range candidates {
		if err := r.process(ctx, entry, numbers); err != nil {
			return err
		}
	}
	return nil
}

// checkDestination recusa numerar a partir do zero quando a pasta sumiu. Com
// o OneDrive desconectado, ela não existe, e as homilias novas recomeçariam
// em 0001.
func (r *syncRun) checkDestination() error {
	if _, err := os.Stat(r.config.DestinationDir); err != nil && len(r.state.Downloaded) > 0 {
		return fmt.Errorf("%w: %s. Confira se o OneDrive está conectado. Nada foi baixado", errMissingFolder, r.config.DestinationDir)
	}
	return nil
}

// process consulta e baixa um vídeo. A falha do vídeo é registrada e não
// interrompe os seguintes. Erro aqui é o que impede de continuar.
func (r *syncRun) process(ctx context.Context, entry ytdlp.Entry, numbers *numberer) error {
	title := cmp.Or(entry.Title, entry.ID)
	// A listagem não traz a data, e o título dela pode vir traduzido.
	video, err := r.service.youtube.FetchVideo(ctx, watchURL(entry.ID))
	if err != nil {
		return r.fail(ctx, entry.ID, title, err)
	}
	video.Title = cmp.Or(video.Title, entry.ID)

	label := numbers.label(entry.ID)
	r.log("Baixando %s: %s", label, video.Title)
	fileName, err := r.download(ctx, entry.ID, label)
	if err != nil {
		return r.fail(ctx, entry.ID, video.Title, err)
	}
	numbers.confirm(entry.ID)
	r.state.recordDownload(entry.ID, downloadRecord{
		Number: label, Title: video.Title, FileName: fileName,
		Origin: originDownload, UploadDate: video.UploadDate,
	})
	r.result.Downloaded = append(r.result.Downloaded, DownloadedItem{label, video.Title, fileName})
	// A cada vídeo, e não no fim: se o computador desligar no meio, o que já
	// foi baixado está registrado.
	return r.save()
}

func (r *syncRun) download(ctx context.Context, videoID, label string) (string, error) {
	if err := cleanStaging(r.config.StagingDir); err != nil {
		return "", err
	}
	file, err := r.service.youtube.DownloadFile(ctx, ytdlp.FileRequest{
		URL:       watchURL(videoID),
		Directory: r.config.StagingDir,
		Template:  label + " - %(title)s.%(ext)s",
		Format:    r.config.VideoFormat,
	})
	if err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return deliver(file, r.config.DestinationDir)
}

// fail decide o que a falha de um vídeo significa.
func (r *syncRun) fail(ctx context.Context, videoID, title string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	kind := ytdlp.Transient
	var failure *ytdlp.Error
	if errors.As(err, &failure) {
		kind = failure.Kind
	}
	message := err.Error()
	switch kind {
	case ytdlp.Blocked:
		return err
	case ytdlp.Private:
		// Nada é registrado: a homilia de amanhã fica na playlist, fechada, até a
		// hora de ser publicada, e não pode gastar as tentativas.
		r.log("Ainda não publicado, fica para a próxima sincronização: %s", title)
	case ytdlp.Permanent:
		r.state.recordUnavailable(videoID, message)
		r.result.Unavailable = append(r.result.Unavailable, UnavailableItem{title, truncate(message, messageLimit)})
		r.log("Fora do ar, encerrando: %s", title)
	default:
		record := r.state.recordFailure(videoID, title, message, timestamp(r.service.now()))
		r.result.Failures = append(r.result.Failures, Failure{
			Title: title, Attempts: record.Attempts, Message: truncate(message, messageLimit),
			Exhausted: record.Attempts >= r.config.MaxAttempts,
		})
		r.log("FALHOU (%dx): %s — %s", record.Attempts, title, truncate(message, 200))
	}
	return r.save()
}

// summarize preenche os totais. Sem full, a sincronização não chegou a olhar
// o acervo, e só o total de arquivos faz sentido no relatório.
func (r *syncRun) summarize(result *Result, full bool) {
	library, err := scanFolder(r.config.DestinationDir)
	if err != nil {
		r.log("AVISO: ler a pasta das homilias: %v", err)
	}
	result.LibraryTotal = len(library)
	if !full {
		return
	}
	result.PendingTotal = len(r.state.Pending)
	result.gaps = findGaps(library)
	for _, gap := range result.gaps {
		r.log("Lacuna na sequência: %s", gap.readable())
	}
}

// listPlaylist lista a playlist e recusa uma lista incompleta: agir sobre ela
// seria concluir que centenas de vídeos saíram do canal.
func (s *Service) listPlaylist(ctx context.Context, url string) ([]ytdlp.Entry, error) {
	playlist, err := s.youtube.ListPlaylist(ctx, url)
	if err != nil {
		return nil, err
	}
	received := len(playlist.Entries)
	if float64(received) < float64(playlist.Declared)*listingTolerance {
		return nil, fmt.Errorf("Listagem truncada: o YouTube declara %d vídeos na playlist, mas só vieram %d. "+
			"Provável yt-dlp desatualizado ou bloqueio temporário. Nada foi baixado.", playlist.Declared, received)
	}
	return playlist.Entries, nil
}

func (s *Service) log(message string) {
	if s.Log != nil {
		s.Log(strings.TrimSpace(message))
	}
}
