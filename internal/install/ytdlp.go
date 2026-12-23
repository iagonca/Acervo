// Package install cuida do que acontece poucas vezes por máquina: copiar o app
// para a pasta dele, iniciar com o Windows, baixar o yt-dlp, o Deno e o ffmpeg,
// migrar a instalação antiga (tarefa agendada + .bat) e desinstalar.
package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/iagonca/Acervo/internal/components"
	"github.com/iagonca/Acervo/internal/update"
)

const (
	ytdlpProgram   = "yt-dlp.exe"
	ytdlpChecksums = "SHA2-256SUMS"
	// ytdlpKept é quantas versões ficam no disco: a atual e a anterior.
	ytdlpKept = 2
)

// ErrCheckFailed indica um yt-dlp que baixou certo e não rodou.
var ErrCheckFailed = errors.New("a versão nova do yt-dlp não passou no teste")

// ytdlpVersion é a data da versão. Com dia e mês sempre em dois algarismos, a
// ordem do texto é a das versões. Ela vira nome de pasta, e por isso nada fora
// do formato é aceito.
var ytdlpVersion = regexp.MustCompile(`^\d{4}\.\d{2}\.\d{2}(\.\d)?$`)

// YtDlp instala o yt-dlp oficial em <Dir>\<versão>\yt-dlp.exe. As versões
// ficam lado a lado, e a mais nova é a que vale: trocar de versão não mexe na
// que estiver rodando.
type YtDlp struct {
	Dir      string
	Releases *update.Client
	// Verify confere a assinatura do projeto sobre a lista de hashes. Fora dos
	// testes é VerifyYtDlpSignature.
	Verify func(data, signature []byte) error
	// Check roda um executável e devolve a versão que ele informa.
	Check func(ctx context.Context, program string) (string, error)
}

func (y YtDlp) program(version string) string { return filepath.Join(y.Dir, version, ytdlpProgram) }

// versions lista as versões instaladas, da mais nova para a mais antiga.
func (y YtDlp) versions() []string {
	entries, _ := os.ReadDir(y.Dir)
	var versions []string
	for _, entry := range entries {
		if ytdlpVersion.MatchString(entry.Name()) && hasFiles(filepath.Join(y.Dir, entry.Name()), ytdlpProgram) {
			versions = append(versions, entry.Name())
		}
	}
	slices.Sort(versions)
	slices.Reverse(versions)
	return versions
}

// Current devolve a versão em uso e o executável dela, ou vazio se não houver.
func (y YtDlp) Current() (version, program string) {
	versions := y.versions()
	if len(versions) == 0 {
		return "", ""
	}
	return versions[0], y.program(versions[0])
}

// Latest devolve a versão mais nova publicada há pelo menos minAge. A espera dá
// tempo de o projeto perceber e retirar uma versão com problema.
func (y YtDlp) Latest(ctx context.Context, minAge time.Duration) (update.Release, error) {
	releases, err := y.Releases.List(ctx)
	if err != nil {
		return update.Release{}, err
	}
	var latest update.Release
	for _, release := range releases {
		if !release.Draft && !release.Prerelease && time.Since(release.PublishedAt) >= minAge &&
			ytdlpVersion.MatchString(release.TagName) && release.TagName > latest.TagName {
			latest = release
		}
	}
	if latest.TagName == "" {
		return latest, update.ErrNoRelease
	}
	return latest, nil
}

// IsNewer diz se a versão publicada é mais nova que a instalada.
func (y YtDlp) IsNewer(release update.Release) bool {
	current, _ := y.Current()
	return release.TagName > current
}

// Install baixa, confere e testa uma versão devolvida por Latest. Ela só passa
// a valer depois de rodar, e a anterior continua no disco.
func (y YtDlp) Install(ctx context.Context, release update.Release, progress components.ProgressFunc) error {
	staging := filepath.Join(y.Dir, "installing")
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	program := filepath.Join(staging, ytdlpProgram)
	sums, err := y.Releases.Fetch(ctx, release, ytdlpChecksums)
	if err != nil {
		return err
	}
	signature, err := y.Releases.Fetch(ctx, release, ytdlpChecksums+".sig")
	if err != nil {
		return err
	}
	if err := y.Verify(sums, signature); err != nil {
		return err
	}
	hash, err := components.ParseChecksum(string(sums), ytdlpProgram)
	if err != nil {
		return err
	}
	if err := y.Releases.Download(ctx, release, ytdlpProgram, hash, program, progress); err != nil {
		return err
	}
	if err := os.Chmod(program, 0o755); err != nil {
		return err
	}
	version, err := y.Check(ctx, program)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCheckFailed, err)
	}
	if version != release.TagName {
		return fmt.Errorf("%w: ele diz ser a %q, e não a %s", ErrCheckFailed, version, release.TagName)
	}
	if err := renameWhenFree(staging, filepath.Join(y.Dir, release.TagName)); err != nil {
		return err
	}
	versions := y.versions()
	for _, old := range versions[min(ytdlpKept, len(versions)):] {
		// Uma versão ainda em uso não sai agora; a próxima instalação tenta de
		// novo.
		_ = os.RemoveAll(filepath.Join(y.Dir, old))
	}
	return nil
}

// renameWhenFree espera o antivírus soltar um executável recém-testado. No
// Windows, a pasta dele não muda de nome enquanto isso.
func renameWhenFree(source, target string) error {
	// Só existe algo aqui se uma versão perdeu o executável.
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	var err error
	for range 10 {
		if err = os.Rename(source, target); err == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return err
}
