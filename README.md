# ShelfBridge

ShelfBridge is a small Go service that exposes ebook and audiobook sources through the [Torznab](https://torznab.github.io/) API. It is designed for Prowlarr, *arr clients, and Bindery, and returns magnets or webseed `.torrent` files for upstream downloads.

It searches LibGen, Anna's Archive, and Z-Library in parallel, normalizes and ranks the results, and exposes Prometheus metrics. Source mirrors are external services and may change or be unavailable.

## Important use and legal notice

You are responsible for complying with the laws, licenses, terms of service, and network policies that apply to you and to every source you configure. ShelfBridge does not host a catalog or grant permission to download copyrighted material. Use it only with sources and content you are authorized to access.

## Quick start

Requirements: Go 1.26.4 or newer in the Go 1.26 series.

```bash
cp .env.example .env
# Set API_KEY to a long random value, then review the source mirrors.
set -a && source .env && set +a
go run ./cmd/shelfbridge
```

The default endpoint is `http://127.0.0.1:8787/torznab/api`. Check the process with:

```bash
curl http://127.0.0.1:8787/health
curl "http://127.0.0.1:8787/torznab/api?t=caps&apikey=$API_KEY"
```

### Docker Compose

The included Compose file runs separate LibGen and Anna's Archive indexers:

```bash
export API_KEY="$(openssl rand -hex 32)"
docker compose -f deploy/docker-compose.yml up --build -d
```

They listen on ports `8787` and `8788`. The Compose example runs as a non-root, read-only container and requires `API_KEY` to be set; replace the example mirrors with sources you are allowed to use.

## Prowlarr and Bindery

Add a **Generic Torznab** indexer with one of these URLs:

| Instance | URL | Category |
| --- | --- | --- |
| LibGen | `http://127.0.0.1:8787/torznab/api` | `7020` (EBook) |
| Anna's Archive | `http://127.0.0.1:8788/torznab/api` | `7020` (EBook) |

Use the same `API_KEY` configured for the service. Enable `3030` as well if you want audiobook results. For Bindery, use `t=book` with separate `title` and `author` parameters; ShelfBridge supports that flow and automatically creates short-lived download IDs.

## Configuration

All settings are environment variables. `.env.example` contains a complete safe template.

| Variable | Default | Description |
| --- | --- | --- |
| `API_KEY` | required | Shared Torznab and download authentication secret |
| `LISTEN_ADDR` | `:8787` | HTTP listen address |
| `PUBLIC_BASE_URL` | `http://127.0.0.1:8787` | URL reachable by the torrent client for proxy webseeds |
| `WEBSEED_MODE` | `proxy` | `proxy` keeps downloads behind ShelfBridge; `origin` exposes the upstream URL |
| `SOURCE_LIBGEN` | `true` | Enable the LibGen adapter |
| `SOURCE_ANNAS` | `true` | Enable the Anna's Archive adapter |
| `SOURCE_ZLIB` | `true` | Enable the Z-Library adapter |
| `LIBGEN_MIRRORS` | see template | Comma-separated search mirrors |
| `LIBGEN_DL_MIRRORS` | see template | Comma-separated download mirrors |
| `ANNAS_DOMAIN` | derived | Anna's Archive hostname used for searches |
| `ZLIB_EMAIL` / `ZLIB_PASSWORD` | empty | Optional Z-Library API credentials |
| `ZLIB_COOKIE` | empty | Optional cookie for a Z-Library mirror |
| `SEARCH_TIMEOUT` | `15s` | Per-search upstream timeout; file transfers have their own |
| `DOWNLOAD_TTL` | `1h` | Lifetime of in-memory download IDs |
| `DOWNLOAD_TIMEOUT` | `30m` | Time allowed for fetching one file; a transfer without data for a minute is given up earlier |
| `DOWNLOAD_WAIT` | `45s` | How long a grab waits for the file before it is answered `503`; the transfer goes on |
| `DATA_DIR` | empty | Directory for fetched files and the Z-Library session; empty uses the temp directory and does not save the session |
| `CACHE_MAX_BYTES` | `2000000000` | Total size of the fetched files; the ones unused for longest are deleted first. `0` is no limit |
| `MAX_RESULTS` | `100` | Maximum results returned per request |
| `MAX_WEBSEED_BYTES` | `524288000` | Maximum upstream file size proxied or hashed |
| `LANGUAGES` | empty | Comma-separated languages to keep, as codes or English names (`en,it,fr`); empty keeps all |
| `LANGUAGES_KEEP_UNKNOWN` | `true` | Keep results whose source gives no language |
| `EXCLUDE_AUDIOBOOKS` | `false` | Never return audiobooks (mp3, m4b, flac, aac, ogg) and leave category `3030` out of the capabilities |
| `MIRROR_CHECK_INTERVAL` | `15m` | How often every mirror is probed; `0` disables the checks |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `LOG_FILE` | empty | Also append the log to this file (stdout is always used) |
| `LOG_FILE_MAX_BYTES` | `10485760` | Size at which `LOG_FILE` is renamed to `<name>.1` and restarted; `0` never rotates |

The service fails fast for missing or invalid required values. Do not commit `.env`, credentials, or cookies.

## File transfers

A torrent needs the hashes of the whole file, so a grab first fetches the book to `DATA_DIR/files`. The transfer runs in the background: if it takes longer than `DOWNLOAD_WAIT` the grab is answered `503` with `Retry-After`, and grabbing the same book again later joins the transfer or uses the finished file. The torrent client is served from that copy. Files not used for 24 hours (or `DOWNLOAD_TTL`, if longer) are deleted, and earlier if all files together exceed `CACHE_MAX_BYTES` (only files in use can take more). At most eight transfers run at once; more wait their turn. A file whose MD5 is not the one LibGen or Anna's Archive lists is refused and fetched again at the next grab.

The service needs a writable directory for this. A read-only container needs a volume or tmpfs for `DATA_DIR` (or for `/tmp`, if `DATA_DIR` is unset), writable by uid `65532`; the included image and Compose file are set up that way. A log line at startup says if the directory cannot be used. Give each instance its own `DATA_DIR`. If the storage is smaller than about 2.5 GB, as a tmpfs often is, lower `CACHE_MAX_BYTES` and leave room for at least one more file of up to `MAX_WEBSEED_BYTES`; otherwise grabs fail once the storage is full.

With `DATA_DIR` set, the Z-Library session is kept in `zlib-session.json` and reused after a restart until the API refuses it. Anyone who can read that file can use the account.

## Mirror health

Mirrors come and go. At startup and every `MIRROR_CHECK_INTERVAL` ShelfBridge probes each configured mirror with a small search (for Z-Library with credentials: the API endpoint) and remembers which ones answered usefully; real searches update the same state. Mirrors known to be down are tried last, and only if no other mirror has answered. A mirror that stops or starts working is logged once (`mirror down`, `mirror back up`).

`/ready` lists every mirror with its state after the word `ready`, and answers `503` when no mirror of any enabled source is usable. `shelfbridge_mirror_up{source,mirror}` carries the same state for Prometheus.

## Logging

ShelfBridge logs to stdout in `key=value` text. Set `LOG_FILE` to keep a copy on disk as well, for example when it runs as a background process without a log collector. One previous file is kept (`<name>.1`).

At `info` each request, search (query, per-source result counts and timings, and how many results survived relevance filtering and dedupe) and download is one line, and failures say which source or download id was involved. Every request to a mirror is logged with its URL, HTTP status, content type, bytes read and duration, and a mirror that is skipped or returns a page without results says why, with the page title (a challenge or block page shows up there). `debug` adds the health/metrics probes. The API key is never written: the query string is not logged and the key in `/file/{apikey}/...` paths is replaced with `[redacted]`, and secret-looking query values in mirror URLs are redacted too. Search terms and book titles are logged, so treat the file as private.

## Endpoints

| Path | Authentication | Purpose |
| --- | --- | --- |
| `/torznab/api?t=caps` | API key | Torznab capabilities |
| `/torznab/api?t=search...` | API key | Search results |
| `/download/{id}` | API key | Magnet or generated torrent |
| `/file/{apikey}/{id}/{name}` | API key in path or header | Proxy webseed stream; supports byte ranges |
| `/health` | none | Liveness probe |
| `/ready` | none | Readiness probe: configuration and mirror state |
| `/metrics` | network protection recommended | Prometheus metrics |

## Development

```bash
gofmt -w $(rg --files -g '*.go')
go vet ./...
go test ./...
go test -race ./...
```

Source adapters should tolerate failed mirrors and reject HTML/ad-interstitial responses. Tests use checked-in fixtures and do not require live upstream access. See [`docs/superpowers/specs/2026-07-11-shelfbridge-design.md`](docs/superpowers/specs/2026-07-11-shelfbridge-design.md) for the original design notes.

## Releases

Tagged releases are built by GitHub Actions with GoReleaser. To install a released command-line binary with Go:

```bash
go install github.com/selmant/shelfbridge/cmd/shelfbridge@v0.2.0
```

Release archives and SHA-256 checksums are published on the [GitHub Releases page](https://github.com/selmant/shelfbridge/releases).

## License

ShelfBridge is licensed under the [MIT License](LICENSE). See [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`SECURITY.md`](SECURITY.md) for project guidance.
