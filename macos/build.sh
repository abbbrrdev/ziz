#!/usr/bin/env bash
# Собирает Ziz для Mac → macos/build/Ziz.app (иконка в меню-баре, ⌥Space).
#   macos/build.sh && open macos/build/Ziz.app
# Адрес сервера берётся из server/.env (ZIZ_DESKTOP_URL) и зашивается в приложение;
# при первом запуске Ziz сам регистрирует этот компьютер на сервере.
# Подписывает сертификатом «Apple Development», если он есть: тогда разрешения macOS
# (Запись экрана, Универсальный доступ, Микрофон) не слетают после пересборки.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/.." && pwd)
cd "$here"

env_get() { grep -E "^$1=" "$root/server/.env" 2>/dev/null | tail -1 | cut -d= -f2- | sed -e 's/^"//' -e 's/"$//'; }
server=${ZIZ_SERVER:-$(env_get ZIZ_DESKTOP_URL || true)}
if [[ -z "$server" ]]; then
  echo "❌ Не знаю адрес сервера: задай ZIZ_DESKTOP_URL в server/.env (или ZIZ_SERVER=http://…:8788 macos/build.sh)" >&2
  exit 1
fi

echo "→ Собираю…"
swift build -c release 2>&1 | grep -vE '^\[[0-9]+/[0-9]+\]' || true
bin=$(swift build -c release --show-bin-path)
[[ -x "$bin/Ziz" ]] || { echo "❌ сборка не удалась (подробно: swift build -c release)" >&2; exit 1; }

app="$here/build/Ziz.app"
pkill -x Ziz 2>/dev/null || true
rm -rf "$app"
mkdir -p "$app/Contents/MacOS"
cp "$bin/Ziz" "$app/Contents/MacOS/Ziz"
sed "s|__ZIZ_SERVER__|$server|" Info.plist > "$app/Contents/Info.plist"

identity=$(security find-identity -v -p codesigning 2>/dev/null | sed -n 's/.*"\(Apple Development[^"]*\)".*/\1/p' | head -1)
if [[ -n "$identity" ]]; then
  codesign --force --sign "$identity" "$app"   # без hardened runtime: иначе микрофону нужен отдельный entitlement
  echo "  подписано: $identity"
else
  codesign --force --sign - "$app"
  echo "  подписано ad-hoc (после пересборки разрешения macOS придётся включить заново)"
fi
echo "✅ $app  (сервер $server)"
echo "   Запуск: open \"$app\"   — появится ✦ в меню-баре, ⌥Space — спросить Ziz"
