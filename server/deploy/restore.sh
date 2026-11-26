#!/usr/bin/env bash
# Restore only into a clean installation; never overwrite an existing state.
set -Eeuo pipefail
umask 077
archive=${1:?Usage: restore.sh BACKUP.tar.age AGE_IDENTITY [TARGET_ROOT]}
identity=${2:?Usage: restore.sh BACKUP.tar.age AGE_IDENTITY [TARGET_ROOT]}
root=${3:-/opt/ziz}
for cmd in age python3; do command -v "$cmd" >/dev/null || { echo "Missing $cmd" >&2; exit 1; }; done
if command -v systemctl >/dev/null; then
load=$(systemctl show -p LoadState --value ziz.service) || { echo 'Cannot verify service state' >&2; exit 1; }
case $load in
  not-found) ;;
  loaded)
    state=$(systemctl show -p ActiveState --value ziz.service) || { echo 'Cannot verify service state' >&2; exit 1; }
    case $state in
      inactive|failed) ;;
      *) echo "Unsafe ziz.service state: $state" >&2; exit 1;;
    esac ;;
  *) echo "Cannot verify service state: $load" >&2; exit 1;;
esac
fi
[[ ! -e $root/.env && ! -e $root/data ]] || { echo 'Target already has .env or data; refusing to overwrite' >&2; exit 1; }
mkdir -p "$root"
stage=$(mktemp -d "$root/.restore.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
# Decrypt to a private directory and validate every member before extraction.
age -d -i "$identity" -o "$stage/archive.tar" "$archive"
python3 - "$stage/archive.tar" "$stage" <<'PY'
import pathlib, sys, tarfile
archive, dest = sys.argv[1:]
with tarfile.open(archive, 'r:') as tf:
    members = tf.getmembers()
    names = set()
    for member in members:
        name = member.name.removeprefix('./').rstrip('/')
        parts = pathlib.PurePosixPath(name).parts
        if (not parts or name.startswith('/') or '..' in parts or
            parts[0] not in ('.env', 'data') or
            (parts[0] == '.env' and len(parts) != 1) or
            not (member.isfile() or member.isdir()) or name in names):
            raise SystemExit('Unsafe archive member')
        names.add(name)
    if '.env' not in names or 'data' not in names:
        raise SystemExit('Archive missing .env or data')
    tf.extractall(dest, members=members)
PY
[[ -f $stage/.env && -d $stage/data ]] || { echo 'Invalid archive structure' >&2; exit 1; }
# The service must have been provisioned with the ziz user before restoring.
id ziz >/dev/null
chown -R ziz:ziz "$stage/.env" "$stage/data"
chmod 600 "$stage/.env"
chmod 700 "$stage/data"
mv -- "$stage/data" "$root/data"
if ! mv -- "$stage/.env" "$root/.env"; then
  mv -- "$root/data" "$stage/data"
  exit 1
fi
echo 'Restored. Verify configuration before starting ziz.service.'
