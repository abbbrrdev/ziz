#!/bin/zsh
# Шаг 2 — запускать в пользователе Ziz.
# Копирует проект в домашнюю папку Ziz, переносит ключ в его Связку ключей
# и стирает временный файл с ключом.
set -euo pipefail
src=/Users/Shared/ziz
dst=$HOME/ziz

if [[ ! -f $src/.openai_key ]]; then
  echo "❌ Нет $src/.openai_key — сначала запусти шаг 1 в своём пользователе." >&2
  exit 1
fi

mkdir -p "$dst"
rsync -a --exclude .openai_key --exclude data "$src/" "$dst/"

security add-generic-password -U -s ziz -a openai -w "$(cat $src/.openai_key)"
rm -f "$src/.openai_key"
echo "✅ Ключ сохранён в Связку ключей пользователя Ziz (ziz/openai), временный файл удалён."

cd "$dst"
sed -i '' 's|^OPENAI_API_KEY=.*|OPENAI_API_KEY=keychain:ziz/openai|' .env
chmod 600 .env
mkdir -p data
echo "✅ Ziz установлен в $dst"
echo
echo "Дальше:"
echo "  cd ~/ziz && ./bin/ziz doctor"
