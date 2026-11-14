# Development plan

The commands below are acceptance steps for the implementation branches. The backend runs independently of the frontend. Start with one recent window, publish it to SQLite, and display the rows in React. Reuse that path for the release features.

## Before branching

- Agree on the wire contract in [OpenAPI](openapi.yaml), including the three `Milestone 1` operations, the shared error object, cursor order, UTC timestamps, and nullability. Go owns validation and serialization. The frontend generates TypeScript types from the contract. Coordinate changes with both owners in the same PR.
- Agree on the input to the SQLite transaction and the query results below, and review `migrations/00001_initial.sql` with the sync and HTTP/API owners. Changes to persisted fields after the initial migration use a new numbered migration.
- Run the [installed-instance checks](maloja-api.md#confirm-on-the-installed-instance). Record the confirmed Maloja version, source timezone, base path and authentication method. Agree on the real import floor and who can reach the deployed dashboard. The default comparison spans 60 completed dates across its two periods, so the floor determines when those deltas can be shown. Keep credentials and personal listening history in local configuration and storage.
- Agree on the [sync window and recovery behavior](sync.md) and the [release statistics and fixture results](statistics.md). The backend uses Go 1.24 or newer and pins Go 1.26.11 in the container build. Pin the frontend Node version when its dependencies land. Keep these seams stable until the first path is working.

### Shared Go and SQLite interfaces

The sync worker calls the Maloja client's `ServerInfo(ctx)` and `ScrobblesPage(ctx, from, until, page, perPage)`. The client types model upstream JSON in `internal/maloja/types.go`. Bounds in this interface are inclusive source dates. The client fixes `reverse=yes`, handles transport errors, and returns decoded rows and paging echoes. The worker maps them to the store's `ListenInput` with `PlayedAtUnix int64`, `Title string`, canonical `Artists []string`, nullable `Album *string`, and nullable `DurationSeconds *int64`.

The store owns `LoadSyncCheckpoint`, `BeginSyncAttempt`, `SavePendingWindow`, `RecordSyncFailure`, and `CommitWindow`. Each accepts a `context.Context`. `BeginSyncAttempt` records when the attempt starts. `SavePendingWindow` records the source date bounds, effective UTC bounds and work kind before a fetch. `CommitWindow` takes that window, validated `[]ListenInput` with multiplicity, and the success time, and writes rows and the checkpoint together. Only the worker writes these fields during serving. The worker exposes a concurrency-safe `Snapshot()` for its current state and active window. The HTTP status handler combines this with `LoadSyncCheckpoint`, using an in-memory failure if a write failed.

| Read boundary | Input and result |
| --- | --- |
| `CheckReady(ctx)` and `LoadSyncCheckpoint(ctx)` | A local readiness result and saved status fields. The HTTP integration combines the checkpoint with current attempt state for the status payload. |
| `ListListens(ctx, query)` | Optional half-open UTC epoch-second bounds, normalized search text, optional `(played_at_epoch, id)` cursor, and `limit`. Return matching rows in the API order, the coverage, and whether one extra row matched. Use this query for both history routes. |
| `ReadOverview`, `ReadRankings`, `ReadActivity`, `ReadComparison` | Half-open UTC epoch-second bounds resolved by HTTP/API. Also pass a limit for rankings, each requested day's bounds for activity, or both ranges for comparison. Count and group using the rules in statistics. Return results and coverage from one read transaction per request. |

HTTP/API encodes a cursor as unpadded base64url of the compact JSON array `[played_at_epoch, id]` for the last returned row. Decode it, require a whole epoch second that can be represented in the API timestamp format and a Viewer ID matching the schema, then pass that pair to the store. The client treats the cursor as opaque.

The initial migration uses `listens` keyed by text `id`, with indexed `(played_at_epoch, id)`, `title`, nullable `album`, nullable `duration_seconds`, and a canonical JSON encoding of the artist array for track grouping. Use `listen_artists(listen_id, artist)` with a composite primary key and a foreign key that cascades on listen deletion. Read credits in binary order and use them for search and artist rankings. Add one `sync_checkpoint` row for the source and import state in [sync](sync.md#checkpoints-failure-and-restart). Use Go `database/sql` with `modernc.org/sqlite` and enable WAL, a bounded busy timeout, and foreign keys on each connection. For release search, register a deterministic SQLite function using Go `strings.ToLower` and use it with `instr` for literal matching. The store returns Go values and owns SQLite queries. The HTTP package owns JSON DTOs. Use the OpenAPI snake_case names in JSON tags, pointers for nullable scalars, and initialized empty slices for arrays. [SQLite driver documentation](https://pkg.go.dev/modernc.org/sqlite)

Use a base `MALOJA_URL` with no embedded credentials, query, or fragment. The HTTP/API owner parses the planned settings in [.env.example](../.env.example). `MALOJA_SOURCE_TIMEZONE` is required. Optional proxy credentials must be supplied as a user and password pair with an HTTPS URL. `LISTEN_ADDR` defaults to `:8080`, `DATABASE_PATH` to `/data/dashboard.db`, and the positive `SYNC_INTERVAL` to `5m`. Use `127.0.0.1:8080` and an isolated ignored database file in development. `SYNC_START_DATE` is optional and uses the persisted-scope rules in [sync](sync.md#initial-import-and-polling).

## Implementation order and ownership

| Order and owner | Files | Inputs, outputs and dependencies | Acceptance check |
| --- | --- | --- | --- |
| 1. HTTP/API integration | `go.mod`, `cmd/dashboard/`, `internal/config/`, `internal/httpapi/{router,health,scrobbles,sync}.go` | Establish the Go module and the read boundary above. Build the Milestone 1 handlers against a fake store. Wire config, the real store and worker once their branches land. Own the public API and local commands. | HTTP tests cover the recent response and empty state, invalid `limit` and `cursor`, and JSON `404`/`405`. With a readable store and a failing Maloja worker, health and recent still return `200`. |
| 2. SQLite | `migrations/00001_initial.sql`, `internal/store/{sqlite,scrobbles}.go`, new `internal/store/sync.go`, shared fixtures in `testdata/demo/` | Start after the Go module and shared store interface are agreed. Provide migrations, window replacement, checkpoint and read methods. Seed tests with normalized synthetic listens. | Apply the migration on a fresh file, replace a window twice with tied timestamps, and verify identical IDs and counts. Force a rollback and reopen the file to confirm the old rows and checkpoint survived. |
| 3. Maloja sync | `internal/maloja/{client,types}.go`, `internal/syncer/worker.go`, `testdata/maloja/` | Implement the pinned read contract with a fixture server and the agreed store methods. Feed validated `ListenInput` slices into `CommitWindow`. Own the worker run loop and rescan logic later used by the CLI. | Simulate a full page followed by HTTP 503. The retry restarts at page 0 with the same bounds and leaves the previous rows readable. Simulate a deletion and correction, then verify both after two matching passes. |
| 4. Frontend | `web/` and frontend mocks | Start in parallel from the approved OpenAPI examples. Implement one recent list and sync status view, then switch the same API calls to the Vite proxy as Go becomes available. | The recent view renders the synthetic rows and handles empty coverage, a missing duration, and an upstream error with cached rows still visible. Verify in the browser against the real Go routes. |

Merge the module setup and store seam first. The HTTP handlers, importer and frontend can then work against their fakes while SQLite implements the real store. Integrate SQLite and the worker, then Go and the Vite view. Once that path passes the milestone walkthrough, add the release work below.

| Owner | Files | Inputs, outputs and dependencies | Acceptance check |
| --- | --- | --- | --- |
| SQLite | `internal/store/{scrobbles,stats}.go` | Apply text and date filters to the committed store. Aggregate per the statistics rules and pass results with coverage to HTTP/API. | Load the shared dataset and verify search, totals, both rankings, and daily buckets including an unscanned day. |
| Maloja sync | `internal/syncer/worker.go`, `testdata/maloja/` | Extend the milestone window logic to cover an older floor and supply the rescan function to the operator CLI. | After an outage beyond the overlap, show contiguous coverage. Rescan an older edited date and verify an upstream deletion and edit reach SQLite. |
| HTTP/API integration | `internal/httpapi/{scrobbles,stats}.go`, `cmd/dashboard/`, `Dockerfile`, `compose.yaml` | Expose the store's release reads, wire the syncer's local rescan function, and package the Go binary and Vite build. | Check all five release operations against OpenAPI. Restart the container with its `/data` volume while the upstream is down and verify reads continue. |
| Frontend | `web/` | Use the five release routes for the date controls, searchable history, rankings, activity and comparison. Reuse sync status to label partial or stale results. | Show the shared dataset's expected counts. Render null comparison deltas and an unscanned activity date as unavailable. |

## Frontend mocks from the contract

Generate `web/src/api/schema.d.ts` with `openapi-typescript` and a package script named `api:types` that runs `openapi-typescript ../docs/openapi.yaml -o src/api/schema.d.ts` from `web/`. `web/src/api/client.ts` imports response types from the generated `paths` and uses relative `/api/v1/...` URLs. Regenerate after changes to the spec. [Generator CLI](https://openapi-ts.dev/cli)

For mock mode, add `web/src/api/mock.ts`. Copy the resolved `value` of `recent` and `freshStore` for recent listens and `idle`, `syncing` and `retryPending` for sync status from the `application/json` examples in [OpenAPI](openapi.yaml). When an example uses a YAML alias, copy the resolved object. Check each copied value with TypeScript `satisfies`, using the route type, such as `paths['/api/v1/listens/recent']['get']['responses'][200]['content']['application/json']`. The `recent` example is for `limit=2`, so use that query for the initial smoke view. Have the client select the matching mock in development with `VITE_MOCK_API=true`. Test empty, syncing and retry states with the other examples. With the flag unset, use `fetch` through Vite's proxy. Add a test that the mock responses still match the examples when the contract changes.

## Verify milestone one on one machine

1. Run `go test ./...`. The backend includes a synthetic HTTP fixture server under `testdata/maloja/server/`, using the validated native routes and source timezone `Europe/Helsinki`. Give it rows A–C from [statistics](statistics.md#shared-synthetic-dataset), with only their timestamps rebased. Take a fixed `FIXTURE_NOW` in RFC 3339 UTC. Place A at noon and B at the last second of the local date before that instant. Place C at `FIXTURE_NOW`. Use the same instant on restart so the fixture still contains three listens. The server filters by date, sorts by time descending, honors the requested page and size, and binds loopback on port `42010`.
2. Start the fixture in one terminal and Go in another after the milestone files land. Use an isolated SQLite file so the acceptance check starts without prior coverage.

   ```bash
   FIXTURE_NOW="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
   FIXTURE_NOW="$FIXTURE_NOW" go run ./testdata/maloja/server
   ```

   ```bash
   mkdir -p ./data/milestone
   MALOJA_URL=http://127.0.0.1:42010 MALOJA_SOURCE_TIMEZONE=Europe/Helsinki \
     DATABASE_PATH=./data/milestone/dashboard.db LISTEN_ADDR=127.0.0.1:8080 \
     SYNC_INTERVAL=5s go run ./cmd/dashboard
   ```

3. From a third terminal, query the API. Expect health to return `{"status":"ok"}`. Wait for sync to finish with a non-null `last_success_at` and `covered_to`. Verify the recent page has the newest two rows, a non-null `next_cursor`, and `coverage` matching sync status at the same checkpoint. Pass that cursor to see the remaining row.

   ```bash
   curl -fsS http://127.0.0.1:8080/api/v1/health
   curl -fsS http://127.0.0.1:8080/api/v1/sync/status
   page=$(curl -fsS 'http://127.0.0.1:8080/api/v1/listens/recent?limit=2')
   printf '%s\n' "$page"
   cursor=$(printf '%s\n' "$page" | jq -er '.next_cursor')
   curl -fsS --get --data-urlencode 'limit=2' --data-urlencode "cursor=$cursor" \
     http://127.0.0.1:8080/api/v1/listens/recent
   ```

4. To test a failure mid-window, start the fixture with
   `FIXTURE_FAIL_PAGE_FILE=./data/milestone/fail-page` and wait for the first import
   to complete. Run `touch ./data/milestone/fail-page`. The fixture pads page zero
   to the requested size and returns 503 on page one. Check sync status for
   `upstream_unavailable` and verify coverage and history match the previous
   successful response. Run `rm ./data/milestone/fail-page` and watch the fixture
   log. After the 30-second retry delay, the first history request uses the same
   bounds and page zero. Check that sync status recovers and that history still
   has three listens.
5. Once the frontend dependencies are set up on the implementation branch, run `npm run api:types`, `npm run build`, then `npm run dev` from `web/` with mock mode unset. Open `http://localhost:5173`. Verify that requests go to the same-origin `/api/v1` path and that the recent rows and sync status match the curl results.
6. Stop the fixture server and wait for the next poll to fail. Confirm sync status shows `error` and keeps its old coverage while `/api/v1/health`, `/api/v1/listens/recent`, and the React view still work. Restart Go with the same SQLite file while Maloja is down. Confirm the old rows remain visible. Restart the fixture using the same `FIXTURE_NOW`, then check that the worker recovers and reimporting the same scrobbles leaves three rows. After container packaging lands, repeat the check against the built image with the `/data` volume and the fixture reachable from the container.

## Verify the release backend

`go test ./...` loads [the synthetic dataset](../testdata/demo/listens.json)
into fresh SQLite files and checks all release responses against the expected
[statistics](statistics.md#shared-synthetic-dataset). The Go checks also cover
backfill, catch-up after a gap, and replacement of an older edited window.

To verify an edit outside the polling overlap, run the fixture with an instant
five days ago. The following commands use GNU `date`.

```bash
mkdir -p ./data/rescan
FIXTURE_NOW="$(date -u -d '5 days ago' +%Y-%m-%dT%H:%M:%SZ)"
printf '%s\n' "$FIXTURE_NOW"
FIXTURE_NOW="$FIXTURE_NOW" FIXTURE_EDIT_FILE=./data/rescan/edit go run ./testdata/maloja/server
```

Start Viewer as in the milestone walkthrough with
`DATABASE_PATH=./data/rescan/dashboard.db` and a `SYNC_START_DATE` at least
seven days ago in the source timezone. Wait for three listens and
`backfill_pending: false`, then stop Viewer and keep the fixture running.
Use the printed `FIXTURE_NOW` in the rescan terminal. Creating the edit file
deletes record B and corrects record A in the fixture.

```bash
FIXTURE_TODAY="$(TZ=Europe/Helsinki date -d "$FIXTURE_NOW" +%F)"
FIXTURE_YESTERDAY="$(TZ=Europe/Helsinki date -d "$FIXTURE_TODAY 1 day ago" +%F)"
touch ./data/rescan/edit
MALOJA_URL=http://127.0.0.1:42010 MALOJA_SOURCE_TIMEZONE=Europe/Helsinki \
  DATABASE_PATH=./data/rescan/dashboard.db \
  go run ./cmd/dashboard rescan --start-date "$FIXTURE_YESTERDAY" --end-date "$FIXTURE_TODAY"
```

Restart Viewer and check that history contains two listens including
`Paper Satellites (Edit)`. The installed-instance checks still require the
team's [Maloja deployment](maloja-api.md#confirm-on-the-installed-instance).
