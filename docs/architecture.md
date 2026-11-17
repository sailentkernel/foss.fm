# Architecture

Maloja owns listening history. Viewer imports the selected Maloja source’s
history into SQLite and serves queries from committed rows. Source selection and
artwork edits are local Viewer settings.

```mermaid
flowchart LR
    M[Maloja native API] -->|Scrobble pages| I[Go Maloja client and sync worker]
    I -->|Commit a scanned date window| S[(SQLite)]
    S -->|Account history and coverage| H[Go dashboard API]
    B[React browser app] <-->|Same-origin session cookie| H
    H -->|Sessions, moderation, settings, and logs| U[(SQLite account store)]
    H -->|Queue visible artwork| A[Go artwork worker]
    A -->|Persist results and thumbnails| S
```

## Repository boundaries

| Path | Owner | Boundary |
| --- | --- | --- |
| `cmd/dashboard/`, `internal/config/` | HTTP/API | Start Go, load server configuration, open and migrate SQLite, wire the worker and HTTP handler, handle shutdown and operator commands. |
| `internal/httpapi/` | HTTP/API | Validate dashboard requests, resolve dates, encode responses and errors from [OpenAPI](openapi.yaml), and mount the API and frontend assets. |
| `internal/maloja/`, `internal/syncer/` | Maloja sync | Handle upstream transport and JSON, schedule and validate scans, normalize records, and call the store to publish results. |
| `internal/viewer/` | Viewer | Cache account viewers, switch source databases, and schedule bounded background work. |
| `internal/accounts/` | Viewer | Own account, session, rate-limit, profile picture, schedule, server settings, and activity log storage. |
| `internal/artwork/` | Artwork | Resolve queued album and artist identities and cache provider thumbnails and attribution. |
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

In production, the Docker build installs the frontend lockfile in a Node 24 stage,
builds Vite, and includes those assets at `/app/web/dist`. Go serves the assets
and `/api/v1` on the same origin. Run one Viewer process per persistent
volume. The account store holds shared rate limits, password hashes,
session digests, profile pictures and scheduled jobs. Each account has a
separate history directory and uses its own Maloja source URL, optional
HTTPS Basic credentials and sync preference. [Setup instructions](../README.md#set-up-viewer)

Account-store migration 1 adds administrator and ban status to account records
and creates the server settings and activity log tables. Existing accounts keep
their IDs and start as active members. The environment provisions the
administrator at server startup. Go checks administrator access on both
`/admin` and the administration API routes.

Go opens account history stores on demand. A cache bounds the number of open
account viewers, and background pools schedule at most four concurrent imports
and two artwork tasks across accounts. A successful job commits to the
account's SQLite store. The API can read committed history during sync and
while Maloja is offline. Manual recovery uses the operator's shell.
[Sync recovery](sync.md#manual-recovery)

The numbered SQLite migrations are embedded in the Go binary. The
`sync_checkpoint` row binds a history database to its source URL and timezone.
Window replacement and checkpoint advancement share a write transaction.
Migration 2 adds a source selector to the first database, settings and artwork
in each history database, and optional album-art metadata on listens. Existing
listen IDs and history stay in their original file. `covered_listens` filters
retained rows by committed coverage when the start date changes.

## Live frontend metadata boundary

`web/src/api/schema.d.ts` is generated from OpenAPI. The browser requests only
relative Viewer API URLs; Maloja credentials remain in Go. There is no production
fixture selector or fallback to generated history. Failed requests display an
error. An upstream sync error can coexist with readable, committed history.

`web/src/model.ts` groups paginated, date-filtered history for the displayed
week, calendar month, and artist map. The artwork service queues album and
artist identities for the items on screen. The queue runs separately from
history imports and serves cached images on the Viewer origin. It uses exact
release and artist evidence for automatic matches and retains missing matches
for 14 days before retrying.
