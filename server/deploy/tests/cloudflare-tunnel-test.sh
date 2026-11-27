#!/usr/bin/env bash
set -euo pipefail
script=$(cd "$(dirname "$0")/.." && pwd)/cloudflare-tunnel.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/bin"
printf '#!/bin/sh\nexit 0\n' > "$tmp/bin/cloudflared"
chmod +x "$tmp/bin/cloudflared"
printf '{}\n' > "$tmp/credentials.json"
export PATH="$tmp/bin:$PATH"
uuid=01234567-89ab-cdef-0123-456789abcdef
out=$(bash "$script" --dry-run "$uuid" ziz.example.com "$tmp/credentials.json")
[[ $out == *'http://127.0.0.1:8790'* && $out == *'Funnel are unchanged'* ]]
for invalid in 'bad' 'a..example.com' '-a.example.com' 'a.example.com/bad'; do
  if bash "$script" --dry-run "$uuid" "$invalid" "$tmp/credentials.json" >/dev/null 2>&1; then
    echo "Accepted invalid hostname: $invalid" >&2; exit 1
  fi
done
if bash "$script" --dry-run 'invalid' ziz.example.com "$tmp/credentials.json" >/dev/null 2>&1; then exit 1; fi
if bash "$script" --dry-run "$uuid" ziz.example.com "$tmp/missing" >/dev/null 2>&1; then exit 1; fi
echo 'cloudflare tunnel dry-run tests passed'
