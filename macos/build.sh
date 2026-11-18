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

# identity: ZIZ_SIGN_IDENTITY переопределяет выбор; иначе — первый валидный
# «Apple Development» из find-identity, пропуская отозванные/просроченные
# (find-identity показывает их тоже, просто без отметки "valid identities" —
# такой сертификат codesign принимает, но macOS потом убирает подписанное
# этим сертификатом приложение в Корзину как вредоносное; задача 45).
identity=${ZIZ_SIGN_IDENTITY:-}
if [[ -z "$identity" ]]; then
  identity=$(security find-identity -v -p codesigning 2>/dev/null \
    | grep -viE 'revoked|expired' \
    | sed -n 's/.*"\(Apple Development[^"]*\)".*/\1/p' \
    | head -1)
fi

# задача 45: встроенный agent-desktop (github.com/vercel-labs/agent-desktop,
# Apache-2.0) — без него сервер не управляет этим компьютером вообще (нет
# легаси-фолбэка). Не фатально здесь: до того как версия/sha256 закреплены в
# fetch-agent-desktop.sh, сборка продолжается без бинарника (клиент тогда
# ищет agent-desktop в /opt/homebrew/bin, /usr/local/bin, PATH — для разработки).
arch=$(uname -m | sed 's/x86_64/x64/')
"$root/fetch-agent-desktop.sh" "mac-$arch" || echo "⚠️  agent-desktop не встроен — см. сообщение выше"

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
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp "$bin/Ziz" "$app/Contents/MacOS/Ziz"
sed "s|\$(ZIZ_SERVER)|$server|" Info.plist > "$app/Contents/Info.plist"
if [[ -e "$here/Resources/agent-desktop" ]]; then
  # исполняемый файл — в Helpers, не в Resources (задача 45); LICENSE/NOTICE остаются
  # в Resources. Подписываем бинарник ДО подписи .app — иначе `codesign --verify --deep`
  # ниже не пройдёт (вложенный код должен быть подписан раньше внешнего).
  mkdir -p "$app/Contents/Helpers"
  cp "$here/Resources/agent-desktop" "$app/Contents/Helpers/agent-desktop"
  cp "$here"/Resources/*.agent-desktop "$app/Contents/Resources/" 2>/dev/null || true
  codesign --force --sign "${identity:--}" --timestamp=none "$app/Contents/Helpers/agent-desktop"
  echo "  agent-desktop встроен (Contents/Helpers) и подписан"
fi

if [[ -n "$identity" ]]; then
  codesign --force --sign "$identity" "$app"   # без hardened runtime: иначе микрофону нужен отдельный entitlement
  echo "  подписано: $identity"
else
  codesign --force --sign - "$app"
  echo "  подписано ad-hoc (после пересборки разрешения macOS придётся включить заново)"
fi

if ! verify=$(codesign --verify --deep --strict "$app" 2>&1); then
  echo "❌ подпись $app не прошла проверку (codesign --verify --deep --strict):" >&2
  echo "$verify" >&2
  exit 1
fi
echo "✅ $app  (сервер $server)"
echo "   Запуск: open \"$app\"   — появится ✦ в меню-баре; удерживай ⌃⌥ и говори, или ⌥Space"
