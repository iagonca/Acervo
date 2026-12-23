#!/usr/bin/env bash
# Confere, assina e publica uma versão. Roda no Mac de quem tem a chave, depois
# de a tag ter sido enviada e de o GitHub ter montado o rascunho da release.
#
# O executável é compilado de novo aqui, a partir da tag local, num container.
# Só é assinado se for idêntico ao do rascunho: assim, nem uma invasão da conta
# do GitHub faz a chave assinar um programa que não veio deste código.
#
# Uso: publish.sh vX.Y.Z
set -euo pipefail

tag="${1:-}"
if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "uso: publish.sh vX.Y.Z" >&2
  exit 1
fi
version="${tag#v}"
repository="iagonca/Acervo"
# A mesma imagem oficial do Go do .devcontainer.
image="golang@sha256:8d48e12ec56735e9358640898b9d9b9fcca110612ed8a5567438c0a1baa24e66"

cd "$(dirname "$0")/../.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

echo "Compilando a $tag a partir da tag local…"
git archive "refs/tags/$tag" | docker run --rm -i "$image" bash -c '
  mkdir /w && cd /w && tar x && .github/scripts/package.sh "$1" /tmp/out >&2 && cat /tmp/out/Acervo.exe
' _ "$version" > "$work/Acervo.exe"

echo "Baixando o rascunho do GitHub…"
gh release download "$tag" --repo "$repository" --pattern Acervo.exe --dir "$work/draft"
if ! cmp "$work/Acervo.exe" "$work/draft/Acervo.exe"; then
  echo "o executável do GitHub é diferente do compilado aqui; nada foi assinado" >&2
  exit 1
fi

echo "Assinando. O macOS vai pedir a sua senha para ler a chave: escolha Permitir, e não Permitir Sempre."
go run ./cmd/sign "$version" "$work/Acervo.exe" > "$work/Acervo.exe.sig"

# O executável vai junto: o do rascunho pode ter sido trocado depois da
# comparação, e o site oferece esse arquivo a quem instala pela primeira vez.
(cd "$work" && shasum -a 256 Acervo.exe > Acervo.exe.sha256)
gh release upload "$tag" "$work"/Acervo.exe{,.sha256,.sig} --repo "$repository" --clobber
gh release edit "$tag" --repo "$repository" --draft=false
echo "$tag publicada."
