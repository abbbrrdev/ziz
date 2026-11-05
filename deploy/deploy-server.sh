#!/usr/bin/env bash
# Ставит или обновляет Ziz на Ubuntu-сервере как systemd-сервис.
# Запускать на Mac из папки проекта:
#   deploy/deploy-server.sh user@server-ip
# Нужен доступ по SSH и sudo на сервере.
set -euo pipefail

host=${1:?"использование: deploy/deploy-server.sh user@server"}
cd "$(dirname "$0")/.."

echo "→ Определяю архитектуру сервера…"
arch=$(ssh "$host" uname -m)
case "$arch" in
  x86_64)        goarch=amd64 ;;
  aarch64|arm64) goarch=arm64 ;;
  *) echo "Неизвестная архитектура: $arch" >&2; exit 1 ;;
esac
bin=bin/ziz-linux-$goarch
if grep -qE '^ZIZ_CHANNEL=.*whatsapp' .env; then
  bin=bin/ziz-wa-linux-$goarch   # сборка с WhatsApp: make wa-server
  [[ -f $bin ]] || { echo "Нет $bin — сначала: make wa-server" >&2; exit 1; }
fi
echo "  $arch → $bin"

# Конфиг для сервера: берём локальный .env, но ключи из Связки ключей
# раскрываем (на Linux её нет); iMessage на Linux не работает — убираем его из каналов.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
while IFS= read -r line || [[ -n $line ]]; do
  if [[ $line =~ ^([A-Z_]+)=keychain:([^/]+)/(.+)$ ]]; then
    value=$(security find-generic-password -s "${BASH_REMATCH[2]}" -a "${BASH_REMATCH[3]}" -w)
    printf '%s=%s\n' "${BASH_REMATCH[1]}" "$value"
  elif [[ $line =~ ^ZIZ_CHANNEL=(.*)$ ]]; then
    channels=$(echo "${BASH_REMATCH[1]}" | tr ',' '\n' | { grep -v imessage || true; } | paste -sd, -)
    printf 'ZIZ_CHANNEL=%s\n' "${channels:-telegram}"
  else
    printf '%s\n' "$line"
  fi
done < .env > "$tmp/ziz.env"
chmod 600 "$tmp/ziz.env"

echo "→ Копирую файлы на сервер…"
scp -q "$bin" "$host:/tmp/ziz.bin"
scp -q "$tmp/ziz.env" "$host:/tmp/ziz.env"
scp -q deploy/ziz.service "$host:/tmp/ziz.service"
if [[ -f data/state.json ]] && ! ssh "$host" test -e /opt/ziz/data/state.json 2>/dev/null; then
  scp -q data/state.json "$host:/tmp/ziz.state.json"   # переносим память Ziz при первой установке
fi

echo "→ Устанавливаю сервис (может спросить пароль sudo)…"
ssh -t "$host" 'set -e
id ziz >/dev/null 2>&1 || sudo useradd --system --home-dir /opt/ziz --shell /usr/sbin/nologin ziz
sudo mkdir -p /opt/ziz/bin /opt/ziz/data
sudo install -m 755 /tmp/ziz.bin /opt/ziz/bin/ziz
sudo install -m 600 -o ziz -g ziz /tmp/ziz.env /opt/ziz/.env
if [ -f /tmp/ziz.state.json ]; then sudo install -m 600 -o ziz -g ziz /tmp/ziz.state.json /opt/ziz/data/state.json; fi
sudo chown -R ziz:ziz /opt/ziz/data
sudo install -m 644 /tmp/ziz.service /etc/systemd/system/ziz.service
sudo shred -u /tmp/ziz.env 2>/dev/null || true
sudo find /tmp -maxdepth 1 -name "ziz.*" -delete
sudo systemctl daemon-reload
sudo systemctl enable ziz >/dev/null 2>&1
sudo systemctl restart ziz
sleep 3
sudo systemctl --no-pager --lines=15 status ziz'

echo
echo "✅ Ziz работает на сервере. Логи: ssh $host sudo journalctl -u ziz -f"
