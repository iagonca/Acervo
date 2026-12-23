#!/usr/bin/env bash
# Gera o PDF do manual com o Chrome do Mac, a partir de uma cópia em que os
# links já são os do site. Sem isso, o PDF guardaria o caminho desta pasta.
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
out="$root/site/manual/manual-do-acervo.pdf"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

cp -R "$root/site" "$work/site"
page="$work/site/manual/index.html"
sed 's#href="\.\./\([^"]*\)"#href="https://iagonca.github.io/Acervo/\1"#g; s#loading="lazy"##g
     s#https://iagonca.github.io/Acervo/estilo.css#../estilo.css#' "$page" > "$page.new"
mv "$page.new" "$page"

"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" --headless=new \
  --user-data-dir="$work/profile" --no-first-run --disable-extensions \
  --no-pdf-header-footer --print-to-pdf="$out" "file://$page" 2>/dev/null

if grep -aq "file://" "$out"; then
  echo "o PDF ficou com caminhos deste computador" >&2
  rm "$out"
  exit 1
fi
echo "$out"
