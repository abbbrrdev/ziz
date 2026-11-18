#!/usr/bin/env bash
# Задача 45, п.1: скачивает закреплённую версию agent-desktop
# (github.com/vercel-labs/agent-desktop, Apache-2.0) под платформу, проверяет
# sha256 архива, распаковывает и кладёт бинарник туда, где его ищут клиенты
# при сборке — чтобы Ziz для Mac/Windows работал из коробки, без ручной
# установки agent-desktop. Версию и хэши держим одним местом здесь;
# обновляются вместе.
#
#   ./fetch-agent-desktop.sh mac-arm64   → macos/Resources/agent-desktop
#   ./fetch-agent-desktop.sh mac-x64     → macos/Resources/agent-desktop
#   ./fetch-agent-desktop.sh win-x64     → windows/bin/agent-desktop.exe
#
# make macos / make windows вызывают это сами (см. корневой Makefile).
# No associative arrays (default macOS bash is 3.2) — a plain case instead.
#
# Релизы agent-desktop — архивы .tar.gz, не голые бинарники; раскладку внутри
# архива заранее не знаем, поэтому ищем нужный файл по имени (find) после
# распаковки, а не по фиксированному пути. sha256 проверяется на самом
# архиве (это и есть опубликованный хэш релиза); раз бинарник сам не имеет
# устойчивого хэша здесь, факт «уже на месте и той версии» хранит отдельный
# файл-маркер <dest>.version рядом с бинарником.
#
# LICENSE/NOTICE agent-desktop кладутся рядом (Apache-2.0 требует их
# распространять вместе с бинарником) — берём их из архива, если они там
# есть, иначе скачиваем raw.githubusercontent отдельно — упомяни их в
# «О программе».
set -euo pipefail

VERSION="1.3.1"
SHA256_MAC_ARM64="9b7b7cfc74892eab46c2c85d6cb7dc4863bf8dab0a222cfcfb8ae4604c69c86c"
SHA256_MAC_X64="469da10cfb68928c58caff88b92b30526e0ca895ac06bc86b7f533b1d9b309b3"
SHA256_WIN_X64="6ee4b1e078f4e78792e79f16e32e4a78b9919464aa3c55629b7e27ed53a08c13"

target=${1:-}
case "$target" in
mac-arm64) asset="agent-desktop-v$VERSION-aarch64-apple-darwin.tar.gz"; want="$SHA256_MAC_ARM64"; dest="macos/Resources/agent-desktop"; binname="agent-desktop" ;;
mac-x64) asset="agent-desktop-v$VERSION-x86_64-apple-darwin.tar.gz"; want="$SHA256_MAC_X64"; dest="macos/Resources/agent-desktop"; binname="agent-desktop" ;;
win-x64) asset="agent-desktop-v$VERSION-x86_64-pc-windows-msvc.tar.gz"; want="$SHA256_WIN_X64"; dest="windows/bin/agent-desktop.exe"; binname="agent-desktop.exe" ;;
*)
  echo "использование: $0 {mac-arm64|mac-x64|win-x64}" >&2
  exit 1
  ;;
esac

root=$(cd "$(dirname "$0")" && pwd)
dest="$root/$dest"
marker="$dest.version"

if [[ -e "$dest" && -f "$marker" && "$(cat "$marker" 2>/dev/null)" == "$VERSION" ]]; then
  echo "✅ agent-desktop $VERSION уже на месте: $dest"
  exit 0
fi

url="https://github.com/vercel-labs/agent-desktop/releases/download/v$VERSION/$asset"
echo "→ скачиваю $url"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
archive="$work/$asset"
curl -fSL "$url" -o "$archive"

got=$(shasum -a 256 "$archive" | cut -d' ' -f1)
if [[ "$got" != "$want" ]]; then
  echo "❌ sha256 архива не совпал: получено $got, ожидалось $want — не ставлю, проверь релиз руками" >&2
  exit 1
fi

extract="$work/extract"
mkdir -p "$extract"
tar xzf "$archive" -C "$extract"

bin=$(find "$extract" -type f -name "$binname" | head -1)
if [[ -z "$bin" ]]; then
  echo "❌ в архиве $asset не нашёлся файл $binname — проверь релиз руками" >&2
  exit 1
fi
chmod +x "$bin"

mkdir -p "$(dirname "$dest")"
mv "$bin" "$dest"
echo "$VERSION" > "$marker"
echo "✅ $dest  (agent-desktop $VERSION, sha256 архива $got)"

licdir=$(dirname "$dest")
for f in LICENSE NOTICE; do
  out="$licdir/$f.agent-desktop"
  found=$(find "$extract" -type f -iname "$f" | head -1)
  if [[ -n "$found" ]]; then
    cp "$found" "$out"
    echo "   + $out (из архива)"
    continue
  fi
  curl -fSL "https://raw.githubusercontent.com/vercel-labs/agent-desktop/v$VERSION/$f" -o "$out" 2>/dev/null \
    && echo "   + $out" || echo "   ⚠️  не удалось получить $f — положи вручную рядом с бинарником"
done
