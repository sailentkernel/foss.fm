# Viewer

Viewer is a self-hosted dashboard for [Maloja](https://github.com/krateng/maloja)
and imported listening history. Search your artists, albums, and songs, see how your listening
changes over time, and explore your collection in Labs.

[Set up Viewer](#set-up-viewer) · [Change the look](#change-the-look) ·
[Run it locally](#run-the-backend-locally)

## Change the look

Go to Preferences → Appearance → Interface style to choose Material You,
Studio, or Classic. Material You is the default and uses rounded controls.
Studio uses terminal-style typography, compact tables, and text in place of artwork.
Classic restores the original Viewer look.

![Appearance preferences in Material You, with a light palette and rounded controls](docs/images/preferences-material-you.webp)

![The same appearance preferences in Classic](docs/images/preferences-classic.webp)

Choose light, dark, or system mode, try a built-in or seasonal theme, or set
your own accent, background, and text colors. Preferences also lets you change
the font, navigation layout and color, and the shapes of artist photos and
album covers. Your choices are saved on this device for your Viewer account.

## Set up Viewer

Run `docker compose up --build` and open Viewer at
[localhost:8080](http://localhost:8080). Choose Create an account, then enter
the Maloja URL reachable from Viewer and the source timezone, or import
listening history files. Test connection checks Maloja's readiness and
scrobbles API. Empty Maloja histories pass the check.

New user passwords must be at least 8 characters. Use View profile to
open your private profile and Edit profile to update your bio or picture.
Sign out from Preferences → Account. Viewer remembers the browser for
30 days from each sign-in. Each account manages its own listening source,
optional HTTPS Basic credentials, timezone, sync interval, history, and artwork.

Viewer automatically finds the first available play and imports all available
history. Overview opens after the first date window commits and defaults to
Lifetime, which shows committed plays as older history is imported. You can
also pick a shorter timeframe or custom dates. The activity charts and calendar
mark unscanned dates.

Total listening time uses recorded time when supplied, estimates missing
durations from Maloja's track lengths, and reports plays for which neither value
is available.

Each account can switch between servers or source timezones. Viewer keeps
a separate history for each URL/timezone pair and restores it when switching
back. Account state lives under `${DATABASE_PATH}.accounts/` on the local volume.
Keep that entire directory, including its account database and history files,
when backing up a stopped Viewer process. Protect the volume and backups
because they contain session verifiers, listening history, and the Maloja
credentials that Viewer needs to make upstream requests.

### Import listening history files

Use Import listening history on the setup screen or in Preferences. Select a
Last.fm scrobbles CSV, Spotify streaming history JSON files, or a Spotify export
ZIP. Both Spotify's regular and Extended Streaming History exports are supported.
Select Import files, then Open imported history to view the library.

Each file is limited to 48 MiB. Imports add plays to the same library for your
Viewer account. Uploading the same file again skips plays already imported.
If you recorded the same listen in Spotify and Last.fm, both plays can appear.
Use Switch to Maloja in Preferences to return to your connected server and
resume its scheduled sync.

### Administration

Set an unused username and a unique password of at least 15 characters in the
server's `.env` file. Replace the example password before starting Viewer.

```dotenv
VIEWER_ADMIN_USERNAME=operator
VIEWER_ADMIN_PASSWORD='replace with your own long password'
```

Run `docker compose up -d --build` to apply the configuration. When running Go
directly, export those variables in the shell before starting the server. You
can load a shell-compatible `.env` with `set -a; . ./.env; set +a`.

Sign in through Viewer to open Administration, or go directly to `/admin`.
Accounts lists users and lets you ban or unban members. A ban revokes active
sessions and prevents new background jobs for that account. Server settings
can close public sign-ups or pause new sync and artwork jobs across the
instance. Jobs in progress can finish. These settings persist in SQLite.

Activity log keeps the latest 2,000 entries, including sign-ins,
administrative changes, and server errors. It omits passwords, session tokens,
request bodies, and query strings. Regular accounts use the website's
registration form and receive HTTP 403 if they try to access administration.

Update the password in `.env` and recreate the container to rotate it and revoke
the administrator's sessions. Removing both variables disables the administrator
on the next start. Administrator usernames remain reserved, and Viewer rejects
configuration that would take over a username registered through the website.

### HTTPS and reverse proxies

Set `VIEWER_PUBLIC_ORIGIN` to the canonical HTTPS origin, for example
`https://viewer.example.com`, and set `VIEWER_TRUSTED_PROXIES` to the CIDRs of
the proxies in your trusted chain. Serve Viewer over HTTPS and restrict the
backend port to your trusted proxies. Preserve the public `Host`, supply one
`X-Forwarded-Proto: https` value, and have the edge replace incoming
`X-Forwarded-For` with the real client address. Trusted inner proxies append
their peer addresses. All proxies send requests to the same Viewer backend
and share its SQLite rate limits. Registration allows five attempts per client
per 15-minute window, with a shared per-minute budget. IPv6 clients share
budgets by /64. Viewer uses one process per local SQLite volume.

Set `VIEWER_MALOJA_ALLOWED_NETWORKS` to explicit CIDRs for private Maloja
servers reachable from Viewer, preferably individual `/32` or `/128`
addresses. Public Maloja servers work by default. Only allow private
destinations that every registrant may connect to. Keep the default loopback
bind for local use. [Environment example](.env.example)

### Upgrade a single-account installation

Register your account and open the initial Connect your listening source screen to
create its blank history database. Use a fresh account if you want to copy
legacy history. Stop Viewer and back up its volume. On the host with that
volume mounted, read the destination account ID from `${DATABASE_PATH}.accounts/accounts.db`
with a local SQLite client, for example
`SELECT id FROM accounts WHERE username = 'your-viewer-username';`.
In that account's directory, replace the blank `history.db` with a consistent
SQLite copy of the old `DATABASE_PATH` (use SQLite's `.backup` command).
Copy any old `<database>.source-<hash>.db` files there as
`history.db.source-<hash>.db` using the same backup method. Keep the original
files and make sure the copies are writable by Viewer. Start Viewer, sign in,
and save the owner's source settings once to schedule sync. Re-enter any
HTTP Basic credentials in Preferences. A new account starts with its own blank
configuration.

## Sync and artwork

Sync now queues a server-side import. Change Automatic sync interval
in Settings to choose a cadence from one minute to one day. The default for
new sources is ten minutes. Sync continues after you close the browser.
A shared worker pool spreads import and backfill across accounts, so jobs can
wait for capacity during busy periods. The dashboard shows coverage, the latest
successful import, active windows, and retry status. Committed history remains
visible during refresh failures.

Online artwork starts off. When enabled, Viewer queues the items displayed
in the dashboard. It uses images served by your Maloja first, including custom
artwork. If there is no usable local image, provider requests contain only the album titles, album artist
credits, artist names, or public identifiers needed for a match. Viewer caches
images locally, so the browser loads them from Viewer. Cached and uploaded
images remain available with online lookups disabled. Enable it under Settings
to fetch missing images.

Click an album cover, artist photo, or its placeholder to manage artwork. You
can upload a JPEG or PNG up to 2 MiB, hide an incorrect image, enter the
MusicBrainz release or artist ID, or restore automatic lookup. Automatic photos
include the creator or requested credit, license, and Commons file link.
[MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API),
[Cover Art Archive API](https://musicbrainz.org/doc/Cover_Art_Archive/API),
[Wikimedia Commons image metadata](https://www.mediawiki.org/wiki/API:Imageinfo)

## Run the backend locally

The Go backend imports Maloja history into SQLite and serves the dashboard API.
The React and TypeScript frontend uses the same-origin API. A fresh installation
starts with an empty listening history and artwork cache.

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
VIEWER_MALOJA_ALLOWED_NETWORKS=127.0.0.1/32 \
  DATABASE_PATH=./data/milestone/dashboard.db LISTEN_ADDR=127.0.0.1:8080 \
  go run ./cmd/dashboard
```

Open the [local frontend](#run-the-live-frontend), register a test account and
add `http://127.0.0.1:42010` with the `Europe/Helsinki` timezone in Settings. To check the backend independently,
run `curl -fsS http://127.0.0.1:8080/api/v1/health` and `go test ./...`.

See the [milestone walkthrough](docs/development.md#verify-milestone-one-on-one-machine)
for pagination and outage checks and [.env.example](.env.example) for settings.
With the dashboard stopped, run the local [rescan command](docs/sync.md#manual-recovery)
with your Viewer username and the same database path.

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

Use Search to find artists, albums, and songs across imported history.
Filter by result type and sort by play count or name. The Overview also lets
you look up artists directly. Artist, album, and song pages link to filtered
listening history. Albums in the navigation opens the full album library.

Use Preferences to set the display timezone and manage your Maloja connection.

Labs collects Activity history, Album quilt (with PNG export), Artist
velocity, Listening grid, Artist bubbles, Artist wall, and Artist map. Each tool
uses the current account's imported listening history and cached artwork. The
activity calendar has its own 3, 6, or 12 month range; Listening grid has a month
picker. Artist Velocity supports quick date ranges and custom periods up to 366 days.
Existing `#atlas` bookmarks still open Artist map inside Labs.
Artist map groups artists by their first genre and links groups with shared
genre tags. Choose Look up genres to request genres from MusicBrainz by artist
name, or edit genres yourself. Genre choices are saved in this browser for
your account and listening source. Artist bubbles ranks artists separately by
plays or listening time and shows their share of the selected timeframe.

Artist wall shows each artist's most-played album cover in the selected
timeframe. The Wall can instead use artist photos or fall back to album covers
when photos are missing. Choose how the Wall sorts artists, how tightly it
packs the gallery, and whether artwork fills each tile or fits inside it. On
the map, choose an artist limit and toggle genre and collaboration links.
Preferences → Labs controls whether Viewer remembers these choices and your
Lab timeframes in this browser.

The overview shows your username and profile picture. Select the picture or
Edit profile to open Preferences, then upload a picture under Account.
Its banner uses cached artwork from your most-played albums in the selected
period, fading to black at the top. Without available artwork, a simple colored
gradient previews the banner with the same fade.
