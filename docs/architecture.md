# Architecture

Maloja Viewer is a read-only dashboard for one Maloja instance. Maloja owns listening history. Viewer imports that history into a rebuildable SQLite database and serves queries from that database. The first milestone imports a small slice and renders recent listens. The first release adds searchable history, date-filtered overview and rankings, daily activity, period comparisons, and sync and coverage indicators.

```mermaid
flowchart LR
    M[Maloja native API] -->|Scrobble pages| I[Go Maloja client and sync worker]
    I -->|Commit a scanned date window| S[(SQLite)]
    S -->|Committed rows and coverage| H[Go dashboard API]
    B[React browser app] -->|GET /api/v1/...| H
    H -->|JSON| B
```

## Repository boundaries

| Path | Owner | Boundary |
| --- | --- | --- |
| `cmd/dashboard/`, `internal/config/` | HTTP/API | Start Go, load server configuration, open and migrate SQLite, wire the worker and HTTP handler, handle shutdown and operator commands. |
| `internal/httpapi/` | HTTP/API | Validate dashboard requests, resolve dates, encode responses and errors from [OpenAPI](openapi.yaml), and mount the API and frontend assets. |
| `internal/maloja/`, `internal/syncer/` | Maloja sync | Handle upstream transport and JSON, schedule and validate scans, normalize records, and call the store to publish results. |
| `internal/store/`, `migrations/` | SQLite | Own schema, transactions, migrations, indexes, checkpoints, history reads, and statistics. |
| `web/src/`, `web/vite.config.ts` | Frontend | Own UI, display timezone selection, request construction, API types and mocks, and the Vite proxy. |
| `Dockerfile`, `compose.yaml`, `.env.example` | HTTP/API | Package the Go binary and built frontend, wire configuration, and mount `/data`. |
| `testdata/maloja/`, `testdata/demo/` | Maloja sync, SQLite and frontend | Keep upstream JSON fixtures in `maloja/` and shared synthetic listening history in `demo/`. Use the examples in the docs as the starting data. |
| `docs/` | Shared | Review changes to the API, import rules, schema boundary, and statistical definitions with the affected owners. |

## A scrobble's path

1. `internal/maloja` requests a page of `/apis/mlj_1/scrobbles`. One example row has `time: 1770760800`, track `Paper Satellites` with credits `Glass Harbor` and `North Circuit`, and `duration: 120`. [Maloja API notes](maloja-api.md)
2. `internal/syncer` validates the envelope and window bounds, normalizes the record, and waits for a matching scan of the full window. `internal/store` then publishes rows, artist credits, and the scan checkpoint in one transaction. SQLite stores the timestamp as an integer in UTC epoch seconds. [Sync plan](sync.md)
3. `GET /api/v1/listens/recent` queries SQLite. Go serializes the timestamp in `played_at` as `2026-02-10T22:00:00Z` and puts the listened duration in `duration_seconds`. In `Europe/Helsinki`, React displays the listen at midnight on February 11. [Dashboard API contract](openapi.yaml)

## Development and production

In development, Vite serves the React app at `http://localhost:5173` and proxies `/api/v1` unchanged to Go at `http://127.0.0.1:8080`. React uses relative API URLs. Go connects to the locally configured SQLite file and to a synthetic Maloja fixture server or the team's instance. [Vite proxy options](https://vite.dev/config/server-options.html#server-proxy), [milestone walkthrough](development.md#verify-milestone-one-on-one-machine)

In production, the Docker build installs the frontend lockfile in a Node 24 stage, builds Vite, and includes those assets at `/app/web/dist`. Go serves those assets and `/api/v1` on the same origin. Use the working directory `/app` so Go can serve `web/dist` locally after a frontend build and at the same relative path in the container. Route `/api/` before the SPA fallback so API misses return JSON. Include IANA timezone data with the Go binary for date filters and source windows. Run one dashboard process with a persistent `/data` volume for `dashboard.db` and SQLite's sidecar files. `MALOJA_URL` is the base URL reachable from the Go process or container. `internal/config` reads the upstream timezone and any proxy credentials from the Go process environment. The Vite build receives only frontend settings.

Go opens the store and applies migrations before serving dashboard reads. An existing database with a matching source can serve reads when SQLite is readable and writes are unavailable, as long as the saved import floor needs no update. Creating the schema or lowering the saved floor requires write access. The worker checks Maloja in the background, and can fail or run while the server reads the last committed data. The dashboard has no application login, so deployment access to the UI and its API belongs to the operator's private network or authenticated reverse proxy. Manual recovery uses the operator's shell on the dashboard host. [Sync recovery](sync.md#manual-recovery)

The initial SQLite migration is embedded in the Go binary. The store tracks
its applied version in SQLite's `user_version`. The `listens` and
`listen_artists` tables hold normalized listens and credits. The
`sync_checkpoint` row binds the database to its source URL and timezone and
records the import floor, coverage, pending window, and attempt metadata.
Window replacement and checkpoint advancement share a write transaction.

## Live frontend metadata boundary

`web/src/api/schema.d.ts` is generated from OpenAPI. The browser requests only
relative Viewer API URLs; Maloja credentials remain in Go. There is no production
fixture selector or fallback to generated history. Failed requests display an
error. An upstream sync error can coexist with readable, committed history.

`web/src/model.ts` groups fully paginated, date-filtered history for the displayed
week, calendar month, or artist map. It does not estimate missing durations or
enrich metadata through third parties. The existing Listen contract has no image
or genre fields. Neutral album labels identify missing artwork. No API or SQLite
schema change is part of this frontend implementation. Adding artwork/genres in
a future change requires review across import, store, API and frontend owners.
