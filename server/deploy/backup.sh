#!/usr/bin/env bash
# Run as root: snapshot the stopped service, encrypt before writing to disk.
set -Eeuo pipefail
umask 077
: "${ZIZ_BACKUP_PUBKEY:?ZIZ_BACKUP_PUBKEY is required}"
: "${ZIZ_BACKUP_TARGET:?ZIZ_BACKUP_TARGET is required}"
root=${ZIZ_BACKUP_ROOT:-/opt/ziz}
dir=${ZIZ_BACKUP_DIR:-/var/backups/ziz}
[[ $ZIZ_BACKUP_TARGET == *:* && $ZIZ_BACKUP_TARGET != :* ]] || { echo 'ZIZ_BACKUP_TARGET must be an rclone remote:path' >&2; exit 1; }
for cmd in age rclone tar flock systemctl python3; do command -v "$cmd" >/dev/null || { echo "Missing $cmd" >&2; exit 1; }; done
[[ -d $root/data && -f $root/.env ]] || { echo 'Missing data or .env' >&2; exit 1; }
mkdir -p "$dir"
chmod 700 "$dir"
exec 9>"$dir/.backup.lock"
flock -n 9 || { echo 'Backup already running' >&2; exit 1; }
[[ $(systemctl show -p LoadState --value ziz.service) == loaded ]] || { echo 'ziz.service is not loaded' >&2; exit 1; }
was_active=0
partial=
cleanup() {
  status=$?
  trap - EXIT
  if [[ $was_active == 1 ]]; then
    systemctl start ziz.service || { echo 'Failed to restart ziz.service' >&2; status=1; }
  fi
  [[ -z $partial ]] || rm -f -- "$partial"
  exit "$status"
}
trap cleanup EXIT
state=$(systemctl show -p ActiveState --value ziz.service)
case $state in
  active)
    # Restart even if stop fails or the resulting state is uncertain.
    was_active=1
    systemctl stop ziz.service
    ;;
  inactive|failed) ;;
  *) echo "Unsafe ziz.service state: $state" >&2; exit 1;;
esac
state=$(systemctl show -p ActiveState --value ziz.service)
case $state in
  inactive|failed) ;;
  *) echo "ziz.service did not stop: $state" >&2; exit 1;;
esac
# Only archive entries accepted by restore; never publish an unrestorable snapshot.
python3 - "$root" <<'PYVALIDATE'
import os, pathlib, stat, sys
root = pathlib.Path(sys.argv[1])
env = (root / '.env').lstat()
data = (root / 'data').lstat()
if not stat.S_ISREG(env.st_mode) or not stat.S_ISDIR(data.st_mode):
    raise SystemExit('Invalid backup root entries')
seen = {(env.st_dev, env.st_ino)}
def fail(error):
    raise error
for base, dirs, files in os.walk(root / 'data', followlinks=False, onerror=fail):
    for name in dirs + files:
        path = pathlib.Path(base) / name
        st = path.lstat()
        if not (stat.S_ISDIR(st.st_mode) or stat.S_ISREG(st.st_mode)):
            raise SystemExit('Unsupported entry in backup data')
        if stat.S_ISREG(st.st_mode):
            key = (st.st_dev, st.st_ino)
            if key in seen:
                raise SystemExit('Hard links are not supported in backup data')
            seen.add(key)
PYVALIDATE
partial=$(mktemp "$dir/.partial.XXXXXXXX")
COPYFILE_DISABLE=1 tar -C "$root" -cf - .env data | age -r "$ZIZ_BACKUP_PUBKEY" -o "$partial"
if [[ $was_active == 1 ]]; then
  systemctl start ziz.service
  was_active=0
fi
name="ziz-$(date -u +%Y%m%dT%H%M%SZ)-$(basename "$partial" | cut -d. -f3).tar.age"
file="$dir/$name"
mv -- "$partial" "$file"
partial=
# Retain the newest 14 locally even if upload fails.
python3 - "$dir" <<'PYRETENTION'
import pathlib, sys
files = sorted((p for p in pathlib.Path(sys.argv[1]).glob('ziz-*.tar.age')
                if p.is_file() and not p.is_symlink()), reverse=True)
for path in files[14:]:
    path.unlink()
PYRETENTION
# A failed upload is a failed backup; keep the encrypted local copy for retry.
rclone copyto "$file" "${ZIZ_BACKUP_TARGET%/}/$name"
echo "Backup uploaded: $name"
