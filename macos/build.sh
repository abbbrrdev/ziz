#!/usr/bin/env bash
# Ziz для Mac.
#   macos/build.sh        → проект Xcode (XcodeGen) и открыть его; дальше ⌘R в Xcode
#   macos/build.sh app    → собрать macos/build/Ziz.app из терминала (XProtect может такую сборку заблокировать)
# Адрес сервера берётся из server/.env (ZIZ_DESKTOP_URL) и зашивается в Info.plist;
# при первом запуске Ziz сам регистрирует этот компьютер на сервере.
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

identity=$(security find-identity -v -p codesigning 2>/dev/null | sed -n 's/.*"\(Apple Development[^"]*\)".*/\1/p' | head -1)

if [[ "${1:-xcode}" == "xcode" ]]; then
  command -v xcodegen >/dev/null || { echo "❌ нужен XcodeGen: brew install xcodegen" >&2; exit 1; }
  team=${ZIZ_TEAM:-}
  if [[ -z "$team" && -n "$identity" ]]; then
    # команда (Team ID) — это OU в сертификате Apple Development
    team=$(security find-certificate -c "$identity" -p 2>/dev/null | openssl x509 -noout -subject 2>/dev/null | sed -n 's/.*OU *= *\([A-Z0-9]\{10\}\).*/\1/p' | head -1)
  fi
  ZIZ_SERVER="$server" ZIZ_TEAM="$team" xcodegen generate --quiet
  echo "✅ Ziz.xcodeproj  (сервер $server${team:+, команда $team})"
  [[ -z "$team" ]] && echo "   В Xcode: Ziz → Signing & Capabilities → Team — выбери свой Apple ID (бесплатный подойдёт)"
  echo "   Дальше в Xcode: ⌘R. Удерживай ⌃⌥ и говори, или ⌥Space."
  pkill -x Ziz 2>/dev/null || true
  open Ziz.xcodeproj
  exit 0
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
sed "s|\$(ZIZ_SERVER)|$server|" Info.plist > "$app/Contents/Info.plist"

if [[ -n "$identity" ]]; then
  codesign --force --sign "$identity" "$app"   # без hardened runtime: иначе микрофону нужен отдельный entitlement
  echo "  подписано: $identity"
else
  codesign --force --sign - "$app"
  echo "  подписано ad-hoc (после пересборки разрешения macOS придётся включить заново)"
fi
echo "✅ $app  (сервер $server)"
echo "   Запуск: open \"$app\"   — появится ✦ в меню-баре; удерживай ⌃⌥ и говори, или ⌥Space"
