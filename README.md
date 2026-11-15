# Maloja Viewer

A self-hosted dashboard for exploring Maloja listening history. The Go backend
imports Maloja history into SQLite and serves the dashboard API. The React and
TypeScript frontend reads the same-origin dashboard API; it includes no bundled
listening history, artist catalogue, album-cover images, or production mock mode.

## Run the backend locally

From the repository root, use Go 1.24 or newer. Start the synthetic Maloja server
in one terminal and keep the timestamp printed by the first command for any
fixture restart.

```bash
FIXTURE_NOW="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
printf '%s\n' "$FIXTURE_NOW"
FIXTURE_NOW="$FIXTURE_NOW" go run ./testdata/maloja/server
```

In a second terminal, use a fresh database and start Viewer.

```bash
mkdir -p ./data/milestone
MALOJA_URL=http://127.0.0.1:42010 MALOJA_SOURCE_TIMEZONE=Europe/Helsinki \
  DATABASE_PATH=./data/milestone/dashboard.db LISTEN_ADDR=127.0.0.1:8080 \
  SYNC_INTERVAL=5s go run ./cmd/dashboard
```

```bash
curl -fsS http://127.0.0.1:8080/api/v1/health
curl -fsS http://127.0.0.1:8080/api/v1/sync/status
curl -fsS 'http://127.0.0.1:8080/api/v1/listens/recent?limit=2'
go test ./...
```

See the [milestone walkthrough](docs/development.md#verify-milestone-one-on-one-machine)
for pagination and outage checks and [.env.example](.env.example) for settings.
With the dashboard stopped, run the local [rescan command](docs/sync.md#manual-recovery)
using the same source and database settings.

For Docker, copy `.env.example` to `.env` and configure a Maloja URL reachable from
the container. Run `docker compose up --build`. Compose publishes on loopback
and persists SQLite, including its sidecars, in the `dashboard-data` volume. The
image builds the locked React frontend in a Node 24 stage and serves its assets
with the Go API. A local `web/dist` is not required.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the team Git workflow.

Start with the [architecture](docs/architecture.md) and the
[four-person implementation plan](docs/development.md). The
[dashboard API contract](docs/openapi.yaml) defines the wire format for Go and
TypeScript. The [Maloja API notes](docs/maloja-api.md), [sync plan](docs/sync.md),
and [statistics rules](docs/statistics.md) define how data reaches that API.

## Run the live frontend

Use Node 24 LTS (`web/.node-version`) and run the Go backend as above.

```sh
cd web
npm ci
npm run api:types
npm test
npm run dev
```

Open http://localhost:5173. Vite proxies relative `/api/v1` requests to Go on
127.0.0.1:8080. For a local production build, run `npm run build`, then start Go
from the repository root so it can serve `web/dist`. `docker compose up --build`
builds both components automatically.

The overview, search, artist map, and calendar use committed imported history.
Calendar sleeves are neutral labels, because the current contract has no artwork
or genre metadata. These fields stay unavailable instead of substituting album
images or invented genres. The map links only artists credited together on an
imported listen. Settings contains appearance themes only.
