#!/usr/bin/env bash
set -euo pipefail
script=$(cd "$(dirname "$0")/.." && pwd)/journal.sh
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
cat > "$tmp/journalctl" <<'MOCK'
#!/usr/bin/env bash
if [[ ${MOCK_FAIL:-0} == 1 ]]; then exit 7; fi
printf '%s\n' 'secret-example bearer abc123' 'message_text=private-example' 'ordinary message'
MOCK
chmod +x "$tmp/journalctl"
export PATH="$tmp:$PATH"
output=$(bash "$script" --dry-run)
[[ $output == *'SystemMaxUse=500M'* && $output == *'MaxRetentionSec=14day'* ]]
output=$(bash "$script" --check)
[[ $output == 'Matching lines: 2' && $output != *'private-example'* ]]
output=$(bash "$script" --check 'secret-example')
[[ $output == 'Matching lines: 1' && $output != *'secret-example'* ]]
[[ $(bash "$script" --check 'missing') == 'Matching lines: 0' ]]
if MOCK_FAIL=1 bash "$script" --check 'missing' > "$tmp/output" 2>&1; then exit 1; fi
if bash "$script" --check '[' > "$tmp/output" 2>&1; then exit 1; fi
printf '%s\n' 'journal tests passed'
