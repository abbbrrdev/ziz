#!/bin/zsh
# Installs the relay only for the currently logged-in macOS user (ziz).
# The server URL and relay token are installation inputs, never committed.
set -euo pipefail

if (( $# < 1 || $# > 2 )); then
  print -u2 "Использование: $0 http://100.x.x.x:8789 [groups]"
  exit 2
fi

server=$1
groups=${2:-off}
case $groups in
  on|true|1|groups) groups=true ;;
  off|false|0) groups=false ;;
  *) print -u2 "Третий аргумент: groups или off"; exit 2 ;;
esac

read -rs "token?Токен ретранслятора: "
print
if [[ -z $token ]]; then
  print -u2 "Токен не может быть пустым"
  exit 2
fi

root=${0:A:h:h}
binary=${ZIZ_IMESSAGE_BINARY:-/Users/Shared/ziz/ziz}
if [[ ! -x $binary ]]; then
  print -u2 "Нет подписанного relay $binary. В корне проекта выполни: make imessage-relay-update"
  exit 1
fi
if ! codesign --verify --strict "$binary" 2>/dev/null; then
  print -u2 "Relay не имеет корректной подписи. В корне проекта выполни: make imessage-relay-update"
  exit 1
fi
if ! "$binary" imessage-relay --check; then
  print -u2 "Нет Full Disk Access для $binary. Добавь этот стабильный путь в System Settings → Privacy & Security → Full Disk Access и повтори make imessage-relay-update."
  exit 1
fi

support="$HOME/Library/Application Support/Ziz"
agents="$HOME/Library/LaunchAgents"
log="$HOME/Library/Logs/ziz-imessage.log"
token_file="$support/imessage-relay.token"
plist="$agents/kz.ziz.imessage-relay.plist"
template="$root/deploy/kz.ziz.imessage-relay.plist"
mkdir -p "$support" "$agents" "${log:h}"
umask 077
print -rn -- "$token" > "$token_file"
chmod 600 "$token_file"

cp "$template" "$plist"
/usr/libexec/PlistBuddy -c "Set :ProgramArguments:0 $binary" "$plist"
/usr/libexec/PlistBuddy -c "Set :ProgramArguments:3 $server" "$plist"
/usr/libexec/PlistBuddy -c "Set :ProgramArguments:5 $token_file" "$plist"
/usr/libexec/PlistBuddy -c "Set :ProgramArguments:6 --groups=$groups" "$plist"
/usr/libexec/PlistBuddy -c "Set :StandardOutPath $log" "$plist"
/usr/libexec/PlistBuddy -c "Set :StandardErrorPath $log" "$plist"
chmod 600 "$plist"

uid=$(id -u)
launchctl bootout "gui/$uid/kz.ziz.imessage-relay" 2>/dev/null || true
launchctl bootstrap "gui/$uid" "$plist"
launchctl kickstart -k "gui/$uid/kz.ziz.imessage-relay"
print "✅ iMessage relay установлен. Логи: $log"
