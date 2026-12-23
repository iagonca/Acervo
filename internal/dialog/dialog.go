// Package dialog abre o seletor de pasta nativo do sistema.
//
// A interface roda no navegador, e uma página não consegue saber o caminho
// de uma pasta escolhida pela pessoa. Então o botão "Escolher…" pede ao app,
// que abre o diálogo nativo e devolve o caminho para o campo da página.
package dialog

import "errors"

// ErrCancelled indica que a pessoa fechou o diálogo sem escolher.
var ErrCancelled = errors.New("nenhuma pasta escolhida")

// ErrUnsupported indica um sistema sem diálogo nativo; a interface deixa só
// o campo de texto.
var ErrUnsupported = errors.New("seletor de pasta indisponível neste sistema")

// PickFolder abre o seletor, começando em initial se ela existir.
func PickFolder(title, initial string) (string, error) {
	return pickFolder(title, initial)
}
