package homilies

import (
	"bytes"
	"encoding/json"
)

// Até a versão 1.x do serviço, os arquivos usavam chaves em português. A
// leitura aceita as duas formas, e a gravação seguinte sai na atual.
var (
	legacyConfigKeys = map[string]string{
		"pasta_destino": "destination_dir", "pasta_staging": "staging_dir",
		"pasta_dados": "data_dir", "formato": "video_format",
		"janela_recuperacao": "recovery_window", "limite_seguranca": "safety_limit",
		"max_tentativas":  "max_attempts",
		"numeros_manuais": "manual_numbers", "notificar_windows": "windows_notifications",
	}
	legacyStateKeys = map[string]string{
		"baixados": "downloaded", "pendentes": "pending", "indisponiveis": "unavailable",
		"ignorados": "ignored", "ultima_execucao": "last_run",
		"ultima_listagem": "last_listing", "ultima_listagem_em": "last_listing_at",
	}
	legacyDownloadKeys = map[string]string{
		"numero": "number", "titulo": "title", "arquivo": "file_name",
		"origem": "origin", "data": "upload_date",
	}
	legacyPendingKeys = map[string]string{
		"titulo": "title", "tentativas": "attempts",
		"ultimo_erro": "last_error", "ultima_tentativa": "last_attempt",
	}
	legacyListedKeys = map[string]string{"titulo": "title"}
)

// decodeWithLegacy preenche target aceitando as chaves antigas. A chave atual
// vence quando as duas estão presentes. Informa se havia alguma antiga.
func decodeWithLegacy(data []byte, keys map[string]string, target any) (bool, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return false, err
	}
	hadLegacy := false
	for legacy, current := range keys {
		value, present := fields[legacy]
		if !present {
			continue
		}
		hadLegacy = true
		if _, exists := fields[current]; !exists {
			fields[current] = value
		}
		delete(fields, legacy)
	}
	// Um null equivale à chave ausente, e o valor padrão de target fica.
	for key, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			delete(fields, key)
		}
	}
	translated, err := json.Marshal(fields)
	if err != nil {
		return false, err
	}
	return hadLegacy, json.Unmarshal(translated, target)
}
