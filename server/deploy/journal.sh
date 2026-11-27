#!/usr/bin/env bash
set -euo pipefail

usage() {
  printf 'Usage: %s --dry-run | --install | --check [PATTERN]\n' "$0" >&2
  printf '%s\n' 'PATTERN is an extended regular expression; --check prints only a match count.' >&2
  printf '%s\n' 'Without PATTERN, searches for common token and message-text indicators.' >&2
  printf '%s\n' 'Heuristics can miss leaks and match harmless lines; zero matches is not proof of safety.' >&2
}

if [[ $# -eq 0 ]]; then usage; exit 2; fi
case "$1" in
  --dry-run|--install)
    [[ $# -eq 1 ]] || { usage; exit 2; }
    if [[ $1 == --dry-run ]]; then
      printf '%s\n' 'Would install /etc/systemd/journald.conf.d/ziz-retention.conf:' '[Journal]' 'SystemMaxUse=500M' 'MaxRetentionSec=14day' 'Would restart systemd-journald.service.'
      exit 0
    fi
    [[ ${EUID} -eq 0 ]] || { printf '%s\n' 'Run --install as root.' >&2; exit 1; }
    install -d -m 0755 /etc/systemd/journald.conf.d
    temp=$(mktemp /etc/systemd/journald.conf.d/.ziz-retention.XXXXXXXX)
    trap 'rm -f -- "$temp"' EXIT
    printf '%s\n' '[Journal]' 'SystemMaxUse=500M' 'MaxRetentionSec=14day' > "$temp"
    chmod 0644 "$temp"
    mv -f -- "$temp" /etc/systemd/journald.conf.d/ziz-retention.conf
    systemctl restart systemd-journald.service
    printf '%s\n' 'Installed journald limits and restarted systemd-journald.'
    ;;
  --check)
    [[ $# -le 2 ]] || { usage; exit 2; }
    [[ $# -eq 1 || -n $2 ]] || { usage; exit 2; }
    pattern=${2-'bearer[[:space:]]+[[:alnum:]_.-]+|sk-[[:alnum:]_-]{10,}|[0-9]{6,}:[[:alnum:]_-]{20,}|(api[_-]?key|access[_-]?token|refresh[_-]?token|authorization|message[_-]?(text|body)|text[_-]?message)[[:space:]"'"'"']*[:=][[:space:]"'"'"']*[^[:space:]"'"'"']+'}
    [[ -n $pattern && $pattern != *$'\n'* ]] || { usage; exit 2; }
    # grep -c emits only the number of matching lines, never their contents.
    # Capture its exit status separately so journalctl failures remain visible.
    if ! count=$(
      set +e
      journalctl -u ziz --no-pager -o cat | grep -iE -c -- "$pattern"
      statuses=("${PIPESTATUS[@]}")
      [[ ${statuses[0]} -eq 0 && ${statuses[1]} -le 1 ]]
    ); then
      printf '%s\n' 'Journal check failed.' >&2
      exit 1
    fi
    printf 'Matching lines: %s\n' "$count"
    ;;
  *) usage; exit 2 ;;
esac
