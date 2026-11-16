# Maloja Viewer

A self-hosted dashboard for exploring Maloja listening history. The Go backend
imports Maloja history into SQLite and serves the dashboard API. The React and
TypeScript frontend reads the same-origin dashboard API; it includes no bundled
listening history, artist catalogue, album-cover images, or production mock mode.

## Set up Viewer

Run `docker compose up --build` and open Viewer at
[localhost:8080](http://localhost:8080). A fresh installation opens the setup
screen. Enter the Maloja base URL reachable **from the Viewer container**, such as
`http://maloja.local:42010/`, and the timezone configured on the Maloja server.
Choose **Test connection** to check Maloja’s database readiness and scrobbles API.
An empty history passes the test.

**Import history from** sets the oldest source-local day to scan. Leave it
blank to import all available Maloja history. Overview opens after the first
date window commits. It defaults to **Lifetime**, which shows all imported
plays as backfill runs. Choose a shorter timeframe or custom dates from the
dropdown. Unscanned dates are marked in the activity charts and calendar.

**Total listening time** uses recorded time when supplied, estimates missing
durations from Maloja's track lengths, and reports plays for which neither value
is available.

Use **Settings** to change the source or the oldest import day. Viewer keeps the
initial source’s history at `DATABASE_PATH` and saves additional URL/timezone
pairs in separate SQLite files beside it. Switching back reopens that history.
Keep the full `dashboard-data` volume when upgrading or taking a backup. If you
move the oldest day forward, earlier cached rows stay on disk and Viewer hides
them until that range is scanned again.

Viewer uses existing `MALOJA_URL`, `MALOJA_SOURCE_TIMEZONE`, and
`SYNC_START_DATE` to initialize settings on upgrade. Saved settings take
precedence after that. For HTTPS reverse-proxy Basic auth, set
`MALOJA_BASIC_USER` and `MALOJA_BASIC_PASSWORD` alongside the matching
`MALOJA_URL` in the server environment. Keep Viewer private or behind an
authenticated reverse proxy. Compose binds Viewer to loopback by default.
[Environment example](.env.example)

## Sync and artwork

**Sync now** starts a server-side import. Viewer runs automatic sync every
**10 minutes** while its Go process is running, including when the browser is
closed. An existing `SYNC_INTERVAL=5m` in `.env` or the service environment
still sets a five-minute interval. Remove that override or set it to `10m` and
restart Viewer to use the new default. The dashboard shows coverage, the latest
successful import, active windows, and retry status. Committed history remains
visible during refresh failures.

**Online artwork** starts off. When enabled, Viewer queues the items displayed
in the dashboard. It uses images served by your Maloja first, including custom
artwork. If there is no usable local image, provider requests contain only the album titles, album artist
credits, artist names, or public identifiers needed for a match. Viewer caches
images locally, so the browser loads them from Viewer. Cached and uploaded
images remain available with online lookups disabled. Enable it under **Settings**
to fetch missing images.

Click an album cover, artist photo, or its placeholder to manage artwork. You
can upload a JPEG or PNG up to 2 MiB, hide an incorrect image, enter the
MusicBrainz release or artist ID, or restore automatic lookup. Automatic photos
include the creator or requested credit, license, and Commons file link.
[MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API),
[Cover Art Archive API](https://musicbrainz.org/doc/Cover_Art_Archive/API),
[Wikimedia Commons image metadata](https://www.mediawiki.org/wiki/API:Imageinfo)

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

For a Docker build, the image builds the locked React frontend in a Node 24
stage and serves the assets with the Go API.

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
The map links artists credited together on an imported listen.

## Listening UI design demo

A separate [interactive design demo](demos/listening-ui/README.md) explores a new
layout, profiles, customization and Labs using fictional history. Run it with
Python 3; no build or Maloja connection is required:

```sh
bash demos/listening-ui/start-demo.sh
```

Open [localhost:5174](http://127.0.0.1:5174/). This prototype is separate from the
production React frontend and does not perform live imports.
