#!/usr/bin/env bash
# Собирает ziz с каналом WhatsApp строго по whatsapp/go.mod — без сетевых
# обращений за новыми версиями (для этого есть `make wa-update`, отдельно
# и осознанно). Нужен Go 1.26+ (на Mac: brew install go).
#   whatsapp/build.sh          → bin/ziz-wa (для этого компьютера)
#   whatsapp/build.sh server   → bin/ziz-wa-linux-amd64 и bin/ziz-wa-linux-arm64 (для сервера)
set -euo pipefail
cd "$(dirname "$0")"

if ! command -v go >/dev/null; then
  echo "❌ Go не установлен. На Mac: brew install go   (на Ubuntu: sudo snap install go --classic)" >&2
  exit 1
fi

ldflags="-s -w -X github.com/rauan/ziz/internal/app.Version=0.5.0-wa"
if [[ "${1:-}" == "server" ]]; then
  for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags "$ldflags" -o "../bin/ziz-wa-linux-$arch" .
    echo "✅ bin/ziz-wa-linux-$arch"
  done
else
  CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o ../bin/ziz-wa .
  echo "✅ bin/ziz-wa — запускай из корня проекта: ./bin/ziz-wa"
fi
