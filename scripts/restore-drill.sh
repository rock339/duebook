#!/usr/bin/env bash
# Restore a backup into a throwaway database and verify it is readable.
# Usage: scripts/restore-drill.sh [backup.json]
# Env: BACKUP_DIR, BACKUP_PASSPHRASE, BIN, WEB_DIR, DRILL_PORT
set -euo pipefail

BACKUP_DIR="${BACKUP_DIR:-/var/backups/finance-suite}"
BIN="${BIN:-./bin/server}"
WEB_DIR="${WEB_DIR:-./web}"
if [ -n "${DRILL_PORT:-}" ]; then
  PORT="$DRILL_PORT"
else
  PORT="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')"
fi

file="${1:-}"
if [ -z "$file" ]; then
  file="$(find "$BACKUP_DIR" -maxdepth 1 -type f -name 'ledger-*.json' -printf '%T@ %p\n' 2>/dev/null | sort -nr | head -1 | cut -d' ' -f2-)"
fi
if [ -z "$file" ] || [ ! -f "$file" ]; then
  echo "no backup file found; pass one as the first argument" >&2
  exit 1
fi
if [ ! -x "$BIN" ]; then
  echo "server binary not found at $BIN; run make build first" >&2
  exit 1
fi

tmp="$(mktemp -d)"
pid=""
cleanup() {
  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT

ADDR="127.0.0.1:$PORT" DB_PATH="$tmp/drill.db" WEB_DIR="$WEB_DIR" \
  API_TOKEN="drill-token" FX_BASE_URL="http://127.0.0.1:9" \
  "$BIN" >"$tmp/server.log" 2>&1 &
pid=$!

ready="no"
for _ in $(seq 1 30); do
  if curl -fsS --max-time 2 "http://127.0.0.1:$PORT/api/v1/healthz" >/dev/null 2>&1; then
    ready="yes"
    break
  fi
  sleep 0.5
done
if [ "$ready" != "yes" ]; then
  echo "drill server did not become ready" >&2
  tail -20 "$tmp/server.log" >&2 || true
  exit 1
fi

payload="$tmp/payload.json"
python3 - "$file" "$payload" <<'PY'
import json, os, sys
with open(sys.argv[1], encoding="utf-8") as fh:
    doc = json.load(fh)
body = {"backup": doc, "passphrase": os.environ.get("BACKUP_PASSPHRASE", ""), "confirm": True}
with open(sys.argv[2], "w", encoding="utf-8") as fh:
    json.dump(body, fh)
PY

curl -fsS --max-time 300 -X POST "http://127.0.0.1:$PORT/api/v1/backups/restore" \
  -H "Authorization: Bearer drill-token" -H "Content-Type: application/json" \
  --data @"$payload" > "$tmp/restore.json"

python3 - "$tmp/restore.json" "$file" <<'PY'
import json, sys
result = json.load(open(sys.argv[1], encoding="utf-8"))
total = int(result.get("total", 0))
if total <= 0:
    raise SystemExit("restore wrote no rows")
print(f"restore ok: {total} rows from {sys.argv[2]}")
for table, count in sorted(result.get("restored", {}).items()):
    if count:
        print(f"  {table}: {count}")
PY

curl -fsS --max-time 10 -H "Authorization: Bearer drill-token" \
  "http://127.0.0.1:$PORT/api/v1/accounts" > "$tmp/accounts.json"
curl -fsS --max-time 10 -H "Authorization: Bearer drill-token" \
  "http://127.0.0.1:$PORT/api/v1/transactions?limit=1" > "$tmp/transactions.json"
python3 - "$tmp/accounts.json" "$tmp/transactions.json" <<'PY'
import json, sys
accounts = json.load(open(sys.argv[1], encoding="utf-8"))["data"]
tx = json.load(open(sys.argv[2], encoding="utf-8"))["data"]
if not accounts:
    raise SystemExit("restored ledger has no accounts")
print(f"post-restore read: accounts={len(accounts)}, has_transactions={bool(tx)}")
PY

echo "drill passed on isolated database $tmp/drill.db (production untouched)"
