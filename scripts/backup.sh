#!/usr/bin/env bash
# Create an encrypted (optional) ledger backup via the API.
# Env: API_BASE, API_TOKEN, BACKUP_DIR, BACKUP_PASSPHRASE, KEEP_DAYS
set -euo pipefail
umask 077

API_BASE="${API_BASE:-http://127.0.0.1:8080/api/v1}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/finance-suite}"
KEEP_DAYS="${KEEP_DAYS:-14}"
: "${API_TOKEN:?API_TOKEN is required}"

mkdir -p "$BACKUP_DIR"
payload="$(python3 -c 'import json,os;print(json.dumps({"passphrase":os.environ.get("BACKUP_PASSPHRASE","")}))')"
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT

for attempt in 1 2 3; do
  if curl -fsS --max-time 120 -X POST "$API_BASE/backups/export" \
      -H "Authorization: Bearer $API_TOKEN" \
      -H "Content-Type: application/json" \
      --data "$payload" -o "$tmp"; then
    break
  fi
  if [ "$attempt" -eq 3 ]; then
    echo "backup failed after 3 attempts" >&2
    exit 1
  fi
  sleep 5
done

python3 - "$tmp" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as fh:
    doc = json.load(fh)
if doc.get("format") != "ledger-backup" or not doc.get("encrypted") and not doc.get("data"):
    raise SystemExit("invalid backup envelope")
PY

file="$BACKUP_DIR/ledger-$(date +%Y%m%d-%H%M%S).json"
mv "$tmp" "$file"
trap - EXIT
( cd "$BACKUP_DIR" && sha256sum "$(basename "$file")" > "$(basename "$file").sha256" )
find "$BACKUP_DIR" -type f -name 'ledger-*.json' -mtime +"$KEEP_DAYS" -delete
find "$BACKUP_DIR" -type f -name 'ledger-*.json.sha256' -mtime +"$KEEP_DAYS" -delete

encrypted="no"
if [ -n "${BACKUP_PASSPHRASE:-}" ]; then encrypted="yes"; fi
echo "backup written: $file ($(stat -c%s "$file") bytes, encrypted=$encrypted)"
