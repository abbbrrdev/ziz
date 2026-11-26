#!/usr/bin/env bash
set -Eeuo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/root/data" "$tmp/backups" "$tmp/remote"
printf 'config\n' > "$tmp/root/.env"
printf 'database\n' > "$tmp/root/data/whatsapp.db"
printf 'wal\n' > "$tmp/root/data/whatsapp.db-wal"
cat > "$tmp/bin/flock" <<'MOCK'
#!/usr/bin/env bash
exit 0
MOCK
cat > "$tmp/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
case $1 in
 show)
   if [[ $3 == LoadState ]]; then echo loaded
   elif [[ -f $MOCK_DIR/transition ]]; then echo activating
   elif [[ -f $MOCK_DIR/active ]]; then echo active
   else echo inactive; fi;;
 is-active) [[ -f $MOCK_DIR/active ]] || exit 3;;
 stop) [[ ! -f $MOCK_DIR/fail-stop ]] || exit 1; rm -f "$MOCK_DIR/active"; echo stop >> "$MOCK_DIR/events";;
 start) touch "$MOCK_DIR/active"; echo start >> "$MOCK_DIR/events";;
esac
MOCK
cat > "$tmp/bin/age" <<'MOCK'
#!/usr/bin/env bash
[[ ! -f $MOCK_DIR/fail-age ]] || exit 1
while [[ $# -gt 0 ]]; do
 case $1 in -r|-i) shift 2;; -o) out=$2; shift 2;; -d) shift;; *) input=$1; shift;; esac
done
if [[ -n ${input:-} ]]; then cp "$input" "$out"; else cat > "$out"; fi
MOCK
cat > "$tmp/bin/rclone" <<'MOCK'
#!/usr/bin/env bash
[[ ! -f $MOCK_DIR/fail-upload ]] || exit 1
cp "$2" "$MOCK_DIR/remote/$(basename "$3")"
MOCK
chmod +x "$tmp/bin/"*
export PATH="$tmp/bin:$PATH" MOCK_DIR="$tmp" ZIZ_BACKUP_ROOT="$tmp/root" ZIZ_BACKUP_DIR="$tmp/backups" ZIZ_BACKUP_PUBKEY=public ZIZ_BACKUP_TARGET=remote:path
touch "$tmp/active"
"$here/backup.sh" >/dev/null
[[ -f $tmp/active && $(cat "$tmp/events") == $'stop\nstart' ]]
backup=$(find "$tmp/remote" -type f -print -quit)
tar -tf "$backup" | grep -qx 'data/whatsapp.db-wal'
touch "$tmp/transition"
if "$here/backup.sh" >/dev/null 2>&1; then echo 'Transitioning service accepted' >&2; exit 1; fi
[[ -f $tmp/active ]]
rm "$tmp/transition"
ln -s /tmp "$tmp/root/data/link"
if "$here/backup.sh" >/dev/null 2>&1; then echo 'Data symlink accepted' >&2; exit 1; fi
[[ -f $tmp/active ]]
rm "$tmp/root/data/link"
ln "$tmp/root/data/whatsapp.db" "$tmp/root/data/hardlink"
if "$here/backup.sh" >/dev/null 2>&1; then echo 'Data hardlink accepted' >&2; exit 1; fi
[[ -f $tmp/active ]]
rm "$tmp/root/data/hardlink"
touch "$tmp/fail-stop"
if "$here/backup.sh" >/dev/null 2>&1; then echo 'Stop failure accepted' >&2; exit 1; fi
[[ -f $tmp/active ]]
rm "$tmp/fail-stop"
touch "$tmp/fail-age"
if "$here/backup.sh" >/dev/null 2>&1; then echo 'Age failure accepted' >&2; exit 1; fi
[[ -f $tmp/active ]]
rm "$tmp/fail-age"
touch "$tmp/fail-upload"
if "$here/backup.sh" >/dev/null 2>&1; then echo 'Upload failure accepted' >&2; exit 1; fi
[[ -f $tmp/active ]]
if env -u ZIZ_BACKUP_TARGET "$here/backup.sh" >/dev/null 2>&1; then echo 'Missing target accepted' >&2; exit 1; fi
for n in $(seq -w 1 16); do touch "$tmp/backups/ziz-20000101T0000${n}Z-test.tar.age"; done
rm "$tmp/fail-upload"
"$here/backup.sh" >/dev/null
[[ $(find "$tmp/backups" -name 'ziz-*.tar.age' | wc -l | tr -d ' ') == 14 ]]
# Mock ownership on developer machines without the service account.
cat > "$tmp/bin/id" <<'MOCK'
#!/usr/bin/env bash
exit 0
MOCK
cat > "$tmp/bin/chown" <<'MOCK'
#!/usr/bin/env bash
exit 0
MOCK
chmod +x "$tmp/bin/id" "$tmp/bin/chown"
rm "$tmp/active"
touch "$tmp/transition"
if "$here/restore.sh" "$backup" identity "$tmp/transition-restore" >/dev/null 2>&1; then echo 'Restore accepted transitioning service' >&2; exit 1; fi
[[ ! -e $tmp/transition-restore ]]
rm "$tmp/transition"
"$here/restore.sh" "$backup" identity "$tmp/restored" >/dev/null
cmp "$tmp/root/data/whatsapp.db-wal" "$tmp/restored/data/whatsapp.db-wal"
if "$here/restore.sh" "$backup" identity "$tmp/restored" >/dev/null 2>&1; then echo 'Overwrite accepted' >&2; exit 1; fi
# Reject traversal and symlinks before writing any restored files.
for kind in traversal symlink; do
  python3 - "$tmp/bad.tar" "$kind" <<'PYBAD'
import io, sys, tarfile
with tarfile.open(sys.argv[1], 'w') as t:
    for name, data in [('.env', b'x'), ('data', None)]:
        i = tarfile.TarInfo(name)
        if data is None: i.type = tarfile.DIRTYPE; t.addfile(i)
        else: i.size = len(data); t.addfile(i, io.BytesIO(data))
    i = tarfile.TarInfo('../escape' if sys.argv[2] == 'traversal' else 'data/link')
    if sys.argv[2] == 'symlink': i.type = tarfile.SYMTYPE; i.linkname = '../../escape'
    t.addfile(i)
PYBAD
  if "$here/restore.sh" "$tmp/bad.tar" identity "$tmp/badroot" >/dev/null 2>&1; then echo 'Unsafe archive accepted' >&2; exit 1; fi
  [[ ! -e $tmp/escape && ! -e $tmp/badroot/data && ! -e $tmp/badroot/.env ]]
done
# Unit absent on a clean systemd machine.
cat > "$tmp/bin/systemctl" <<'MOCK'
#!/usr/bin/env bash
case $1 in is-active) exit 4;; show) echo not-found;; *) exit 1;; esac
MOCK
chmod +x "$tmp/bin/systemctl"
"$here/restore.sh" "$backup" identity "$tmp/clean" >/dev/null
[[ -f $tmp/clean/.env ]]
echo 'Backup tests passed' 
