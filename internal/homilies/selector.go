package homilies

import (
	"fmt"
	"slices"

	"github.com/iagonca/Acervo/internal/ytdlp"
)

// tooManyError é o disjuntor: novidades demais de uma vez indicam estado
// perdido ou playlist reordenada. Baixar tudo renumeraria o acervo.
type tooManyError struct {
	count, limit int
	emptyState   bool
}

func (e *tooManyError) Error() string {
	message := fmt.Sprintf("%d vídeos apareceram como novos de uma vez, acima do limite de %d. Nada foi baixado. ", e.count, e.limit)
	if e.emptyState {
		return message + "O serviço ainda não foi configurado nesta máquina: indique o ponto de partida " +
			"(Homilias → Ponto de partida, no app) para registrar o que já está na pasta."
	}
	return message + "Isso costuma indicar registro perdido ou playlist reordenada, e não homilias inéditas. " +
		"Em Homilias → Playlist e pasta, use Reler a pasta e confira a playlist. Se não resolver, indique de novo o ponto de partida."
}

// selectCandidates escolhe o que baixar, do mais antigo para o mais novo.
//
// Não há cursor de "último baixado": um vídeo publicado fora de ordem ficaria
// abaixo dele e nunca seria visto. O critério é estar entre as posições
// recentes e ainda não ter sido resolvido.
func selectCandidates(entries []ytdlp.Entry, s *state, config Config) ([]ytdlp.Entry, error) {
	var candidates []ytdlp.Entry
	// Um vídeo pode estar duas vezes na playlist, e só deve ganhar um número.
	seen := map[string]bool{}
	ordinary := 0
	for i, entry := range entries {
		if i >= config.RecoveryWindow && !s.CatchUp[entry.ID] {
			continue
		}
		if !seen[entry.ID] && !s.isKnown(entry.ID) && s.Pending[entry.ID].Attempts < config.MaxAttempts {
			if !s.CatchUp[entry.ID] {
				ordinary++
			}
			seen[entry.ID] = true
			candidates = append(candidates, entry)
		}
	}
	if ordinary > config.SafetyLimit || (config.SafetyLimit == 0 && len(candidates) > 0) {
		return nil, &tooManyError{len(candidates), config.SafetyLimit, len(s.Downloaded) == 0}
	}
	slices.Reverse(candidates)
	// A confirmação não libera outras novidades em massa nem aumenta o limite por rodada.
	if len(candidates) > config.SafetyLimit {
		candidates = candidates[:config.SafetyLimit]
	}
	return candidates, nil
}

// includeForced acrescenta os vídeos que a pessoa mandou baixar agora. Eles
// ignoram a janela, as tentativas e o limite. A ordem da playlist é mantida
// para a numeração seguir a da publicação, e o que não está nela vai no fim.
func includeForced(entries, candidates []ytdlp.Entry, s *state, forced []string) []ytdlp.Entry {
	chosen := map[string]bool{}
	for _, candidate := range candidates {
		chosen[candidate.ID] = true
	}
	var outside []string
	added := false
	for _, videoID := range forced {
		if _, downloaded := s.Downloaded[videoID]; downloaded || chosen[videoID] {
			continue
		}
		chosen[videoID], added = true, true
		if !slices.ContainsFunc(entries, func(e ytdlp.Entry) bool { return e.ID == videoID }) {
			outside = append(outside, videoID)
		}
	}
	if !added {
		return candidates
	}
	var result []ytdlp.Entry
	for _, entry := range slices.Backward(entries) {
		if chosen[entry.ID] {
			delete(chosen, entry.ID)
			result = append(result, entry)
		}
	}
	slices.Sort(outside)
	for _, videoID := range outside {
		result = append(result, ytdlp.Entry{ID: videoID})
	}
	return result
}
