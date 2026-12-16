#!/usr/bin/env bash
# One-command local start: builds the single binary, creates the data directory,
# then serves the API and Web UI. First visit performs administrator setup.
set -euo pipefail

cd "$(dirname "$0")/.."

ADDR="${ADDR:-:8080}"
DB_PATH="${DB_PATH:-./data/ledger.db}"
API_TOKEN="${API_TOKEN:-}"
EXPOSE_RESET_TOKEN="${EXPOSE_RESET_TOKEN:-0}"

mkdir -p "$(dirname "$DB_PATH")" bin

if [[ ! -x bin/server ]] || find cmd internal go.mod go.sum -newer bin/server -print -quit | grep -q .; then
  echo "building bin/server ..."
  CGO_ENABLED=0 go build -trimpath -o bin/server ./cmd/server
fi

echo "Duebook will listen on ${ADDR}"
echo "Data: ${DB_PATH}"
if [[ -z "$API_TOKEN" ]]; then
  echo "First run: open http://localhost${ADDR#:} and create the administrator."
else
  echo "Legacy bootstrap token enabled (API_TOKEN is set for scripts)."
fi
echo

exec env \
  ADDR="$ADDR" \
  DB_PATH="$DB_PATH" \
  WEB_DIR="${WEB_DIR:-./web}" \
  API_TOKEN="$API_TOKEN" \
  EXPOSE_RESET_TOKEN="$EXPOSE_RESET_TOKEN" \
  ./bin/server
