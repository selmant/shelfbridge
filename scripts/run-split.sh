#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

if [[ ! -f .env ]]; then
  echo "missing .env — copy from .env.example and set API_KEY" >&2
  exit 1
fi

start() {
  local label=$1 envfile=$2
  (
    set -a
    # shellcheck disable=SC1091
    source .env
    # shellcheck disable=SC1091
    source "$envfile"
    set +a
    echo "starting $label ($INDEXER_NAME) on $LISTEN_ADDR"
    exec go run ./cmd/shelfbridge
  )
}

start libgen deploy/env.libgen.example &
start annas deploy/env.annas.example &
wait
