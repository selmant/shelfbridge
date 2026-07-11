# AnnaIndexer Design Spec

Date: 2026-07-11

## Summary

AnnaIndexer is a Go Torznab bridge that searches Libgen, Anna's Archive, and Z-Library on demand and exposes results to Prowlarr and Bindery. Usenet/Newznab is out of scope.

## Architecture

Live-search proxy with parallel source adapters, normalized dedupe/ranking, Torznab RSS output, and in-memory TTL download IDs. Magnets pass through directly; direct downloads are served via proxy webseed torrents so qBittorrent only needs to reach AnnaIndexer.

## Integration

- Prowlarr: Generic Torznab at `/torznab/api`
- Bindery: sync from Prowlarr or add Torznab URL directly
- qBittorrent: magnets or webseed `.torrent` files

## Sources

| Source | Search | Resolve |
|--------|--------|---------|
| Libgen | HTML search.php | get.php by MD5 |
| Anna's Archive | search page / __NEXT_DATA__ | md5 detail page |
| Z-Library | /s/{query} HTML | /dl/{id} redirect |

## Download strategy

1. Prefer magnet on Torznab item when available
2. Else `/download/{id}` returns `.torrent` with webseed URL pointing to `/file/{id}`
3. `/file/{id}` proxies upstream direct URL

## Out of scope

Newznab, web UI, local AA dumps, Redis, FlareSolverr, Bindery plugin
