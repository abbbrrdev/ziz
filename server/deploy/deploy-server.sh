#!/usr/bin/env bash
# Ставит или обновляет Ziz на Ubuntu-сервере как systemd-сервис.
# Запускать на Mac из папки проекта:
#   deploy/deploy-server.sh user@server-ip
# Нужен доступ по SSH и sudo на сервере.
set -euo pipefail

host=${1:?"использование: deploy/deploy-server.sh user@server"}
cd "$(dirname "$0")/.."

# Telegram (getUpdates) и WhatsApp (одна сессия) не терпят две запущенные
# копии serve. Relay iMessage — отдельный клиент Messages и безопасно может
# работать под другим пользователем macOS во время деплоя.
serve_pids=$(pgrep -u "$(id -u)" -f '(/|^)bin/ziz(-wa)?( serve)?$' || true)
if [[ -n $serve_pids ]]; then
  echo "⚠️  У текущего пользователя запущен ziz serve (PID: $serve_pids) — останови его (Ctrl+C), иначе он будет конфликтовать с сервером." >&2
  exit 1
fi

echo "→ Определяю архитектуру сервера…"
arch=$(ssh "$host" uname -m)
case "$arch" in
  x86_64)        goarch=amd64 ;;
  aarch64|arm64) goarch=arm64 ;;
  *) echo "Неизвестная архитектура: $arch" >&2; exit 1 ;;
esac
bin=bin/ziz-linux-$goarch
rebuild="GOOS=linux GOARCH=$goarch CGO_ENABLED=0 go build -trimpath -ldflags '-s -w' -o $bin ./cmd/ziz"
if grep -qE '^ZIZ_CHANNEL=.*whatsapp' .env; then
  bin=bin/ziz-wa-linux-$goarch   # сборка с WhatsApp
  rebuild="make wa-server"
fi
[[ -f $bin ]] || { echo "Нет $bin — сначала: $rebuild" >&2; exit 1; }
if [[ -n $(find cmd internal whatsapp -name '*.go' -newer "$bin" 2>/dev/null | head -1) ]]; then
  echo "Код новее, чем $bin — пересобери: $rebuild" >&2
  exit 1
fi
echo "  $arch → $bin"

# Конфиг для сервера: берём локальный .env, но ключи из Связки ключей
# раскрываем (на Linux её нет). iMessage остаётся в каналах: Linux обслуживает
# только защищённый relay API, а chat.db и AppleScript остаются на Mac.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
while IFS= read -r line || [[ -n $line ]]; do
  if [[ $line =~ ^([A-Z_]+)=keychain:([^/]+)/(.+)$ ]]; then
    value=$(security find-generic-password -s "${BASH_REMATCH[2]}" -a "${BASH_REMATCH[3]}" -w)
    printf '%s=%s\n' "${BASH_REMATCH[1]}" "$value"
  else
    printf '%s\n' "$line"
  fi
done < .env > "$tmp/ziz.env"
chmod 600 "$tmp/ziz.env"

# Всё кладём в приватную папку ~/.ziz-deploy (700), а не в общий /tmp:
# там ключи из .env и сессия WhatsApp.
echo "→ Копирую файлы на сервер…"
ssh "$host" 'rm -rf ~/.ziz-deploy && mkdir -m 700 ~/.ziz-deploy'
scp -q "$bin" "$host:.ziz-deploy/ziz.bin"
scp -q "$tmp/ziz.env" "$host:.ziz-deploy/ziz.env"
scp -q deploy/ziz.service "$host:.ziz-deploy/ziz.service"
# Память и сессия WhatsApp ставятся только при первой установке (сервер их не перезапишет).
if [[ -f data/state.json ]]; then scp -q data/state.json "$host:.ziz-deploy/state.json"; fi
if [[ -f data/whatsapp.db ]]; then scp -q data/whatsapp.db "$host:.ziz-deploy/whatsapp.db"; fi

echo "→ Устанавливаю сервис (может спросить пароль sudo)…"
ssh -t "$host" 'set -e
S="$HOME/.ziz-deploy"
id ziz >/dev/null 2>&1 || sudo useradd --system --home-dir /opt/ziz --shell /usr/sbin/nologin ziz
sudo mkdir -p /opt/ziz/bin /opt/ziz/data
sudo systemctl stop ziz 2>/dev/null || true
sudo install -m 755 "$S/ziz.bin" /opt/ziz/bin/ziz
sudo install -m 600 -o ziz -g ziz "$S/ziz.env" /opt/ziz/.env
for f in state.json whatsapp.db; do
  if [ -f "$S/$f" ] && ! sudo test -e "/opt/ziz/data/$f"; then
    sudo install -m 600 -o ziz -g ziz "$S/$f" "/opt/ziz/data/$f"
    echo "  перенёс $f с Mac (первая установка)"
  fi
done
sudo chown -R ziz:ziz /opt/ziz/data
sudo chmod 700 /opt/ziz/data
sudo install -m 644 "$S/ziz.service" /etc/systemd/system/ziz.service
shred -u "$S/ziz.env" 2>/dev/null || true
rm -rf "$S"
sudo systemctl daemon-reload
sudo systemctl enable ziz >/dev/null 2>&1
sudo systemctl restart ziz
sleep 3
sudo systemctl --no-pager --lines=20 status ziz'

echo
echo "✅ Ziz работает на сервере. Логи: ssh -t $host sudo journalctl -u ziz -f"
if [[ -f data/whatsapp.db ]]; then
  echo "⚠️  Сессия WhatsApp теперь на сервере — больше не запускай ziz-wa на Mac с этой же папкой data/."
fi
