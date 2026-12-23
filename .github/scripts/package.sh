#!/usr/bin/env bash
# Gera o Acervo.exe e o Acervo.exe.sha256, no formato que o app espera.
#
# O resultado é o mesmo byte a byte em qualquer máquina com o Go do go.mod, e é
# assim que o publish.sh confere o que o GitHub montou.
#
# Uso: package.sh <versão> <pasta de saída>
set -euo pipefail

version="$1"
out="$(mkdir -p "$2" && cd "$2" && pwd)"

cd "$(dirname "$0")/../.."
# -H windowsgui: sem janela de console. -s -w: sem tabela de símbolos.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
  -trimpath -buildvcs=false -ldflags "-X main.version=$version -s -w -H windowsgui" \
  -o "$out/Acervo.exe" ./cmd/acervo
cd "$out"
sha256sum Acervo.exe > Acervo.exe.sha256
ls -l
