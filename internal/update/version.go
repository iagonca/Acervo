// Package update busca versões novas nas releases públicas do GitHub e troca o
// executável do app, com caminho de volta se a versão nova não subir.
package update

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

// Version é uma versão semântica simples (MAJOR.MINOR.PATCH).
//
// Sufixos de pré-release não são aceitos de propósito: uma release marcada
// como pré-release no GitHub nunca é instalada, e a tag não precisa carregar
// essa informação.
type Version struct {
	Major, Minor, Patch int
}

// ParseVersion lê "1.2.3" ou "v1.2.3".
func ParseVersion(text string) (Version, error) {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(text), "v"), ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("versão inválida %q", text)
	}
	numbers := make([]int, 3)
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("versão inválida %q", text)
		}
		numbers[i] = n
	}
	return Version{numbers[0], numbers[1], numbers[2]}, nil
}

func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare devolve -1, 0 ou 1.
func (v Version) Compare(other Version) int {
	return cmp.Or(cmp.Compare(v.Major, other.Major), cmp.Compare(v.Minor, other.Minor), cmp.Compare(v.Patch, other.Patch))
}

// Newer diz se v é mais nova que other.
func (v Version) Newer(other Version) bool { return v.Compare(other) > 0 }
