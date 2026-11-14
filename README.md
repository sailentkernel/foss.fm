# Maloja Viewer

A self-hosted dashboard for exploring Maloja listening history. The Go backend
imports Maloja history into SQLite and serves the dashboard API. The React and
TypeScript frontend is scaffolded separately.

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
image includes a local `web/dist` if it exists when you build the image.

See [CONTRIBUTING.md](CONTRIBUTING.md) for the team Git workflow.

Start with the [architecture](docs/architecture.md) and the
[four-person implementation plan](docs/development.md). The
[dashboard API contract](docs/openapi.yaml) defines the wire format for Go and
TypeScript. The [Maloja API notes](docs/maloja-api.md), [sync plan](docs/sync.md),
and [statistics rules](docs/statistics.md) define how data reaches that API.
