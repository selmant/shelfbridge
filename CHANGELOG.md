# Changelog

All notable changes to ShelfBridge are documented here.

## [Unreleased]

**Upgrading:** fetched files are now stored on disk. A read-only container needs a writable `DATA_DIR` or `/tmp`; the included Compose file uses a volume.

- Fetched files are checked against the MD5 that LibGen and Anna's Archive list, and their total size is limited by `CACHE_MAX_BYTES`.
- When several sources have the same file, LibGen is preferred over Anna's Archive and Z-Library, whose accounts have a daily download limit.
- File transfers have their own limit (`DOWNLOAD_TIMEOUT`) instead of `SEARCH_TIMEOUT`, run in the background and are kept on disk (`DATA_DIR`), so a slow grab can be repeated and the webseed no longer fetches the book a second time.
- Z-Library: the session is saved in `DATA_DIR` and reused until the API refuses it, instead of logging in every 55 minutes and at every start.

- Z-Library API: search results parse again (the API now sends numbers for `id` and `year`), carry MD5, language and year, and downloads use the `/eapi/book/{id}/{hash}/file` link, cached until it expires because each new link counts against the account's daily limit.

- Mirror health: mirrors are probed at startup and every `MIRROR_CHECK_INTERVAL`, dead ones are tried last, and the state is shown on `/ready`, in the log and as `shelfbridge_mirror_up`.
- `EXCLUDE_AUDIOBOOKS` drops audiobook results and the audiobook category.
- `LANGUAGES` keeps only results in the listed languages (`LANGUAGES_KEEP_UNKNOWN` for results without one). The Z-Library API results now carry their language.

- LibGen: a mirror that does not answer with a LibGen search page is reported as a source error instead of an empty result.
- Z-Library: the HTML search keeps cookies (no more redirect loop on mirrors that set one), and a browser-check page is reported as a source error.

- Request, search, per-source and download log lines, with the API key kept out of them.
- Every upstream mirror request is logged (URL, status, content type, bytes, duration), and skipped mirrors and pages without results say why.
- `LOG_LEVEL`, and `LOG_FILE` / `LOG_FILE_MAX_BYTES` to also write the log to a size-rotated file.

## [0.1.0] - 2026-07-14

Initial public release.

- Torznab capabilities, search, and book endpoints.
- Parallel LibGen, Anna's Archive, and Z-Library source adapters.
- Magnet and proxy webseed torrent downloads.
- Prometheus metrics and health/readiness endpoints.
- Configurable limits, timeouts, mirror lists, and source selection.
- Docker Compose deployment and multi-platform release artifacts.
- MIT licensing and contributor/security guidance.

[Unreleased]: https://github.com/selmant/shelfbridge/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/selmant/shelfbridge/releases/tag/v0.1.0
