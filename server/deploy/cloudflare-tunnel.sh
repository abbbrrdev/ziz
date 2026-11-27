#!/usr/bin/env bash
# Install an already-created, locally managed Cloudflare Tunnel on Linux.
set -euo pipefail

usage() {
  echo "Usage: $0 [--dry-run] TUNNEL_UUID HOSTNAME CREDENTIALS_JSON" >&2
  echo "Create the tunnel and DNS route with cloudflared first; this script does not modify DNS or Funnel." >&2
}
dry_run=false
if [[ ${1:-} == --dry-run ]]; then dry_run=true; shift; fi
if [[ $# -ne 3 ]]; then usage; exit 2; fi
tunnel=$1 hostname=$2 credentials=$3
if [[ ! $tunnel =~ ^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$ ]]; then
  echo 'Invalid tunnel UUID' >&2; exit 2
fi
if [[ ${#hostname} -gt 253 || ! $hostname =~ ^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$ || $hostname != *.* || $hostname == *..* ]]; then
  echo 'Invalid hostname' >&2; exit 2
fi
IFS=. read -r -a labels <<< "$hostname"
for label in "${labels[@]}"; do
  if [[ ${#label} -gt 63 || $label == -* || $label == *- ]]; then echo 'Invalid hostname' >&2; exit 2; fi
done
if [[ ! -f $credentials || ! -r $credentials ]]; then echo 'Credentials file is not readable' >&2; exit 2; fi
if ! command -v cloudflared >/dev/null 2>&1; then echo 'Install cloudflared first' >&2; exit 1; fi
cloudflared_bin=$(command -v cloudflared)
if [[ $cloudflared_bin != /* || $cloudflared_bin == *[[:space:]]* ]]; then echo 'cloudflared must have an absolute path without whitespace' >&2; exit 1; fi

# Accept only canonical loopback addresses and a numeric, nonzero TCP port.
tunnel_addr=${ZIZ_TUNNEL_ADDR:-127.0.0.1:8791}
if [[ $tunnel_addr =~ ^(127\.0\.0\.1|\[::1\]):([0-9]{1,5})$ ]]; then
  port=${BASH_REMATCH[2]}
  if (( 10#$port < 1 || 10#$port > 65535 )); then
    echo 'Invalid ZIZ_TUNNEL_ADDR port' >&2; exit 2
  fi
else
  echo 'ZIZ_TUNNEL_ADDR must be 127.0.0.1:port or [::1]:port' >&2; exit 2
fi

config_dir=/etc/ziz-cloudflared
unit=/etc/systemd/system/ziz-cloudflared.service
if [[ -e $config_dir || -L $config_dir || -e $unit || -L $unit ]]; then
  echo 'Existing Ziz tunnel configuration found; refusing to overwrite it' >&2; exit 1
fi
if $dry_run; then
  printf 'Would configure tunnel %s for %s -> http://%s\n' "$tunnel" "$hostname" "$tunnel_addr"
  printf 'Would install %s and %s, then enable and start ziz-cloudflared.service\n' "$config_dir" "$unit"
  echo 'DNS and Tailscale Funnel are unchanged; forwarded headers are not trusted by this script.'
  exit 0
fi
if [[ $(id -u) -ne 0 ]]; then echo 'Run as root (or use --dry-run)' >&2; exit 1; fi
umask 077
install -d -m 700 "$config_dir"
install -m 600 -- "$credentials" "$config_dir/credentials.json"
cat > "$config_dir/config.yml" <<EOF
tunnel: $tunnel
credentials-file: $config_dir/credentials.json
ingress:
  - hostname: $hostname
    service: http://$tunnel_addr
  - service: http_status:404
EOF
cat > "$unit" <<EOF
[Unit]
Description=Ziz Cloudflare Tunnel
Wants=network-online.target
After=network-online.target

[Service]
Type=simple
ExecStart=$cloudflared_bin --no-autoupdate --config $config_dir/config.yml tunnel run
Restart=on-failure
RestartSec=5s
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true

[Install]
WantedBy=multi-user.target
EOF
chmod 644 "$unit"
systemctl daemon-reload
systemctl enable --now ziz-cloudflared.service
echo 'Tunnel service enabled. Check its status and confirm the DNS route separately; Funnel was not changed.'
