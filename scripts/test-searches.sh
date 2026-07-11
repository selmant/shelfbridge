#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ -f .env ]]; then
  set -a
  # shellcheck disable=SC1091
  source .env
  set +a
fi

: "${API_KEY:?Set API_KEY in .env}"
BASE="${PUBLIC_BASE_URL:-http://127.0.0.1:8787}"

search_book() {
  local title=$1 author=$2
  echo "--- $title / $author ---"
  curl -sG "$BASE/torznab/api" \
    --data-urlencode "t=book" \
    --data-urlencode "title=$title" \
    --data-urlencode "author=$author" \
    --data-urlencode "cat=7020" \
    --data-urlencode "limit=5" \
    --data-urlencode "apikey=$API_KEY" \
    | rg -o '<response[^>]+>|<title>[^<]+</title>|source=[^<]+' \
    | rg -v '<title>annaindexer</title>' \
    | head -6
  echo
}

echo "caps book-search:"
curl -s "$BASE/torznab/api?t=caps&apikey=$API_KEY" | rg 'book-search|7020' || true
echo

search_book "Dune" "Frank Herbert"
search_book "The Name of the Wind" "Patrick Rothfuss"
search_book "1984" "George Orwell"
