package homilies

// Latest é o arquivo de maior número na pasta.
type Latest struct {
	Number   string `json:"number"`
	Title    string `json:"title"`
	FileName string `json:"file_name"`
	// Path e LiturgicalDay são só para a tela.
	Path          string `json:"-"`
	LiturgicalDay string `json:"-"`
}

// Status é o resumo do acervo.
type Status struct {
	DestinationDir string   `json:"destination_dir"`
	PlaylistURL    string   `json:"playlist_url"`
	Files          int      `json:"files"`
	NextNumber     string   `json:"next_number"`
	Latest         *Latest  `json:"latest"`
	KnownIDs       int      `json:"known_ids"`
	Pending        int      `json:"pending"`
	Unavailable    int      `json:"unavailable"`
	Ignored        int      `json:"ignored"`
	Gaps           []string `json:"gaps"`
	LastRun        string   `json:"last_run"`
	LastListingAt  string   `json:"last_listing_at"`
	// NeedsAnchor indica pasta com homilias e estado vazio: sem a ancoragem,
	// a sincronização pararia no limite de segurança.
	NeedsAnchor bool `json:"needs_anchor"`
}

// Situações de um item da biblioteca.
const (
	ItemDownloaded    = "downloaded"
	ItemPending       = "pending"
	ItemUnavailable   = "unavailable"
	ItemIgnored       = "ignored"
	ItemNotDownloaded = "not_downloaded"
)

// LibraryItem é uma linha da biblioteca. Os campos presentes dependem da
// situação.
type LibraryItem struct {
	Status        string `json:"status"`
	ID            string `json:"id"`
	Number        string `json:"number"`
	Title         string `json:"title"`
	FileName      string `json:"file_name"`
	Path          string `json:"path"`
	Size          int64  `json:"size"`
	UploadDate    string `json:"upload_date"`
	LiturgicalDay string `json:"liturgical_day"`
	Attempts      int    `json:"attempts"`
	Error         string `json:"error"`
	LastAttempt   string `json:"last_attempt"`
	Position      int    `json:"position"`
}

// Gap é um dia litúrgico ausente na sequência.
type Gap struct {
	Day      string `json:"day"`
	After    string `json:"after"`
	Readable string `json:"readable"`
}

// Library cruza a pasta, o estado e a última listagem da playlist.
type Library struct {
	Items         []LibraryItem  `json:"items"`
	Gaps          []Gap          `json:"gaps"`
	Counts        map[string]int `json:"counts"`
	LastListingAt string         `json:"last_listing_at"`
}

// Entry é um vídeo como aparece numa listagem.
type Entry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// AnchorOptions é o que a tela de ancoragem precisa.
type AnchorOptions struct {
	BatchLimit      int
	HighestNumber   string
	HighestFileName string
	Options         []Entry
}

// AnchorResult é o que a ancoragem fez.
type AnchorResult struct {
	Marked       int
	Anchor       string
	AnchorNumber string
}

// PlaylistInfo é o suficiente para confirmar que o link é o da playlist certa.
type PlaylistInfo struct {
	URL     string
	Title   string
	Channel string
	Total   int
	Recent  []Entry
}

// PlaylistChange é o resultado de trocar a playlist.
type PlaylistChange struct {
	PlaylistURL string
	Changed     bool
	NeedsAnchor bool
}
