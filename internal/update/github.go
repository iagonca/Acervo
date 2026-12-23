package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/iagonca/Acervo/internal/components"
)

// AppAsset é o nome do executável anexado às versões do app.
const AppAsset = "Acervo.exe"

// DefaultAPIURL é a API pública do GitHub.
const DefaultAPIURL = "https://api.github.com"

var (
	// ErrNoRelease indica um repositório sem versão publicada, ou que não
	// existe mais.
	ErrNoRelease = errors.New("nenhuma versão publicada")
	// ErrRateLimited indica o limite de requisições da API esgotado.
	ErrRateLimited = errors.New("limite de consultas ao GitHub atingido; tente mais tarde")
)

// Asset é um arquivo anexado a uma release.
type Asset struct {
	Name string `json:"name"`
	// URL é o endereço público do arquivo.
	URL string `json:"browser_download_url"`
}

// Release é uma versão publicada no GitHub.
type Release struct {
	TagName     string    `json:"tag_name"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []Asset   `json:"assets"`
}

func (r Release) asset(name string) (Asset, error) {
	for _, asset := range r.Assets {
		if asset.Name == name {
			return asset, nil
		}
	}
	return Asset{}, fmt.Errorf("a versão %s não tem o arquivo %s", r.TagName, name)
}

// Client consulta as versões de um repositório público, sem login.
type Client struct {
	HTTP    *http.Client
	BaseURL string
	Owner   string
	Repo    string
}

// NewClient cria um cliente com tempo limite folgado para os downloads.
func NewClient(owner, repo string) *Client {
	return &Client{HTTP: components.NewHTTPClient(10 * time.Minute), BaseURL: DefaultAPIURL, Owner: owner, Repo: repo}
}

// Latest devolve a última versão publicada. O GitHub já deixa de fora os
// rascunhos e as pré-releases.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	var release Release
	return release, c.query(ctx, "/releases/latest", &release)
}

// List devolve as versões mais recentes, inclusive pré-releases.
func (c *Client) List(ctx context.Context) ([]Release, error) {
	var releases []Release
	return releases, c.query(ctx, "/releases?per_page=10", &releases)
}

func (c *Client) query(ctx context.Context, path string, target any) error {
	url := fmt.Sprintf("%s/repos/%s/%s%s", c.BaseURL, c.Owner, c.Repo, path)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	response, err := c.HTTP.Do(request)
	if err != nil {
		return fmt.Errorf("consultar as versões: %w", err)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return ErrNoRelease
	case http.StatusForbidden, http.StatusTooManyRequests:
		return ErrRateLimited
	default:
		return fmt.Errorf("resposta inesperada do GitHub: %s", response.Status)
	}
	data, err := components.ReadLimited(response.Body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("resposta do GitHub ilegível: %w", err)
	}
	return nil
}

// Fetch baixa um anexo pequeno para a memória.
func (c *Client) Fetch(ctx context.Context, release Release, name string) ([]byte, error) {
	asset, err := release.asset(name)
	if err != nil {
		return nil, err
	}
	return components.Fetch(ctx, c.HTTP, asset.URL)
}

// Download baixa um anexo que precisa ter esse SHA-256.
func (c *Client) Download(ctx context.Context, release Release, name, sha256, destination string, progress components.ProgressFunc) error {
	asset, err := release.asset(name)
	if err != nil {
		return err
	}
	return components.DownloadVerified(ctx, c.HTTP, asset.URL, sha256, destination, progress)
}

// FetchUpdate baixa a versão nova do app para o lugar em que ela espera a
// troca. Um arquivo sem a assinatura certa é apagado.
func (c *Client) FetchUpdate(ctx context.Context, release Release, version string, self SelfUpdate) error {
	signature, err := c.Fetch(ctx, release, AppAsset+".sig")
	if err != nil {
		return err
	}
	asset, err := release.asset(AppAsset)
	if err != nil {
		return err
	}
	if err := components.Download(ctx, c.HTTP, asset.URL, self.newPath(), nil); err != nil {
		return err
	}
	return self.accept(version, string(signature))
}
