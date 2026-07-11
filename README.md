# AnnaIndexer

Torznab bridge for Libgen, Anna's Archive, and Z-Library. Add it to Prowlarr as a Generic Torznab indexer; Bindery can sync it from there.

## Features

- Parallel search across Libgen, Anna's Archive, and Z-Library
- Torznab `caps`, `search`, and `book` endpoints
- Magnet links when available
- Direct downloads exposed as webseed `.torrent` files (proxy mode)
- Prometheus metrics at `/metrics`

## Quick start

```bash
cp .env.example .env
# edit API_KEY and mirrors

export $(grep -v '^#' .env | xargs)
go run ./cmd/annaindexer
```

Or with Docker (split indexers):

```bash
docker compose -f deploy/docker-compose.yml up --build
```

- **Libgen:** `http://127.0.0.1:8787/torznab/api`
- **Anna's Archive:** `http://127.0.0.1:8788/torznab/api`

### Split indexers (recommended)

Libgen and Anna's Archive behave differently (resolve paths, failure rates). Run two instances:

```bash
cp .env.example .env   # shared API_KEY + mirrors
chmod +x scripts/run-split.sh
./scripts/run-split.sh
```

Or run one at a time:

```bash
set -a && source .env && source deploy/env.libgen.example && set +a
go run ./cmd/annaindexer   # :8787

set -a && source .env && source deploy/env.annas.example && set +a
go run ./cmd/annaindexer   # :8788
```

| Instance | Port | Env overlay |
|----------|------|-------------|
| `annaindexer-libgen` | 8787 | `deploy/env.libgen.example` |
| `annaindexer-annas` | 8788 | `deploy/env.annas.example` |

Add **two** Torznab indexers in Prowlarr/qBittorrent (same `API_KEY`, different URLs).

## Prowlarr setup

1. Settings → Indexers → Add → **Generic Torznab** (twice if split)
2. Libgen URL: `http://annaindexer-libgen:8787/torznab/api` (or `:8788` for Anna's)
3. API Key: same as `API_KEY`
4. Categories: enable **7020** (EBook) and optionally **3030** (Audiobook)
5. Test and save

## Bindery setup

Bindery searches ebook indexers via **Torznab `t=book`** with separate `title` + `author` and category **`7020`** (not the broad `7000` parent). AnnaIndexer matches that flow.

1. **Via Prowlarr (recommended):** add annaindexer to Prowlarr, then Bindery → Settings → Indexers → Prowlarr sync.
2. **Direct Torznab:** Settings → Indexers → Add → Torznab URL `http://annaindexer:8787/torznab/api`, API key, categories **`7020`**.
3. Set qBittorrent as download client for torrent results from this indexer.

### What Bindery sends (tier 1)

```
GET /torznab/api?t=book&title=Dune&author=Frank+Herbert&cat=7020&limit=100&apikey=...
```

Fallback tiers use `t=search&q=...` with the same `cat=7020`.

### Verified example searches

These return relevant EPUB hits when `ANNAS_DOMAIN=annas-archive.gl` is reachable:

| Title | Author |
|-------|--------|
| Dune | Frank Herbert |
| The Name of the Wind | Patrick Rothfuss |
| 1984 | George Orwell |
| Twenty Thousand Leagues Under the Sea | Jules Verne |

Quick local check:

```bash
source .env
./scripts/test-searches.sh
```

Or manually:

```bash
curl -s "http://127.0.0.1:8787/torznab/api?t=book&title=Dune&author=Frank%20Herbert&cat=7020&apikey=$API_KEY" | rg '<title>|total='
```

### Prowlarr indexer settings

- **Categories:** only `7020` (Bindery drops parent `7000` anyway)
- **Test:** caps + search should succeed
- **Seed ratio:** optional; Bindery can read Prowlarr seed criteria on sync

## Configuration

See `.env.example` for all options. Key variables:

| Variable | Description |
|----------|-------------|
| `API_KEY` | Required Torznab auth key |
| `INDEXER_NAME` | Torznab caps title (default: derived from enabled `SOURCE_*`) |
| `PUBLIC_BASE_URL` | Base URL qBittorrent uses for webseed proxy (`/file/{id}`) |
| `WEBSEED_MODE` | `proxy` (default) or `origin` |
| `LIBGEN_MIRRORS` | Comma-separated Libgen search mirrors |
| `ANNAS_DOMAIN` | Anna's Archive hostname (e.g. `annas-archive.gl`) |
| `ZLIB_EMAIL` / `ZLIB_PASSWORD` | Z-Library API login (recommended over HTML scrape) |
| `ZLIB_URL` | Z-Library API base URL |
| `ZLIB_COOKIE` | Optional cookie for Z-Library mirror |

## Endpoints

| Path | Purpose |
|------|---------|
| `/torznab/api?t=caps` | Capabilities |
| `/torznab/api?t=search&q=...` | Search |
| `/download/{id}` | Grab torrent/magnet |
| `/file/{id}` | Proxied file stream (webseed) |
| `/health` | Liveness |
| `/ready` | Readiness |
| `/metrics` | Prometheus |

## Notes

- Usenet/Newznab is not supported; keep your existing Usenet indexers separate.
- Mirror URLs change frequently — update env vars when searches fail.
- Download IDs expire after `DOWNLOAD_TTL` (default 1h).
