# Navidrome Viewer

Viewer is a self-hosted listening dashboard for [Navidrome](https://www.navidrome.org/). It stores plays in SQLite. Search your artists, albums, and songs, see how your listening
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
the font and navigation layout and color. Choose shapes separately for buttons
and menus, album covers, and artist and profile photos. Your choices are saved
on this device for your Viewer account.

## Set up Viewer

Run `docker compose up -d --build`, open [localhost:8080](http://localhost:8080),
and create a Viewer account for each listener. For a remote setup, configure the
[HTTPS reverse proxy](#https-and-reverse-proxies) first.

### Link Navidrome

1. Set these environment variables on **Navidrome**, then restart or recreate
   its service. Use the Viewer URL reachable by the Navidrome server.

   ```dotenv
   ND_LISTENBRAINZ_ENABLED=true
   ND_LISTENBRAINZ_BASEURL=https://your-viewer.example.com/1/
   ```

2. Sign in to Viewer as the listener. Open **Preferences → Navidrome** and
   select **Generate API key**. Copy the key from the panel before leaving
   Preferences.

3. In that Navidrome user's **Personal Settings**, enable **Scrobble to
   ListenBrainz**, paste the Viewer token, and save. Repeat for each user.
   Navidrome calls Viewer's token validation endpoint while linking.
4. Play a track until Navidrome scrobbles it. Check Viewer’s recent listens and
   Overview. New activity starts arriving after linking. The setup does not
   automatically replay previous listens.

[Navidrome scrobbling setup](https://www.navidrome.org/docs/usage/features/scrobbling/) ·
[Navidrome configuration reference](https://navidrome.org/docs/usage/configuration-options/)

Each Viewer account has one active key. **Generate new API key** replaces
it. Paste the replacement into Navidrome. **Revoke API key** disables future
submissions from that key. Viewer stores only the key’s hash and shows the
secret once, when generated. Treat it as a password.

Operators can also manage keys from the host with the same data volume.

```sh
docker compose exec -T dashboard /app/dashboard token rotate --account your-viewer-username
docker compose exec -T dashboard /app/dashboard token revoke --account your-viewer-username
```

For a local Go install, substitute `go run ./cmd/dashboard` for the Docker
command prefix and use the same `DATABASE_PATH` as the running service.
[Token API](docs/openapi.yaml)

### Listening time and past history

The Overview reports exact listening time when a submission includes elapsed
playback. Navidrome's built-in forwarder normally supplies only the full track
length, so the dashboard shows an approximate total for those plays. Plays with
neither duration still count and are listed as missing time in the duration
details. Click the time-unit control to switch between hours and minutes where
available. [Navidrome payload source](https://github.com/navidrome/navidrome/blob/master/adapters/listenbrainz/agent.go)

To add previously saved data, go to **Preferences → Listening history** and
choose **Import listening history**. Each upload can be up to 48 MiB. Viewer
accepts `state/malojadb.sqlite` from an extracted Maloja backup, the JSON file
produced by `maloja export`, Last.fm CSV, and Spotify streaming history JSON or
ZIP. A ListenBrainz client can also submit dated
batches as `import`. These plays appear in the same local history as Navidrome.
Maloja SQLite imports allow up to 64 credits per track or album and limit
decoded history and credit data. For large Maloja libraries, split a JSON
export into smaller files.
File imports skip existing occurrences with the same timestamp to the second,
title, and artist credits. Title and artist matching is case-insensitive, and
album and duration differences are ignored. Different timestamps can still
produce separate entries for a play.
[Maloja export command](https://github.com/krateng/maloja/blob/master/maloja/__main__.py)

[Receiver compatibility, duration fields, and retry behavior](docs/listenbrainz.md)

Each account has a 512 MiB SQLite history limit, including cached artwork.
Larger existing histories remain readable and can reuse their allocated pages.
On Linux, macOS, FreeBSD, and Windows, Viewer checks the data volume before each
history write and limits growth using a 256 MiB free-space buffer. Imports and
receiver submissions report HTTP 507 when a storage limit prevents a write.

### Administration

Set `VIEWER_ADMIN_USERNAME` in the server’s `.env` file to promote an existing
active account in that deployment. Leave `VIEWER_ADMIN_PASSWORD` unset to keep
its current password. Set both variables to create an administrator or assign a
new password to an existing account. Administrator and member passwords must
be at least 8 characters and at most 512 bytes. Replace the example password
with your own before starting Viewer.

```dotenv
VIEWER_ADMIN_USERNAME=veepine
VIEWER_ADMIN_PASSWORD='replace-with-your-own-password'
```

Run `docker compose up -d --build` to apply the configuration. When running Go
directly, export those variables in the shell before starting the server. You
can load a shell-compatible `.env` with `set -a; . ./.env; set +a`. Start Viewer
with the same `DATABASE_PATH` as the existing account.

Sign in through Viewer to open Administration, or go directly to `/admin`.
Accounts lists users and lets you ban, unban, or delete members. A ban revokes active sessions and receiver tokens, and prevents new artwork
jobs for that account. Server settings can close public sign-ups or pause
new artwork jobs across the instance. Jobs in progress can finish. These settings persist in SQLite.

Activity log keeps up to 2,000 administrative changes and 2,000 operational
events, including sign-ins and server errors. It samples repeated anonymous
request errors once per minute per event type. It omits passwords, session tokens,
receiver tokens, request bodies, and query strings. Regular accounts use the website's
registration form and receive HTTP 403 if they try to access administration.

Promotion preserves the existing account and history and revokes its sessions.
Update the password in `.env` and recreate the container to rotate it and revoke
the administrator’s sessions. Removing both variables disables the administrator
on the next start.

To delete your own account, open **Preferences → Account → Delete account**.
Both deletion flows require typing the account username. Deletion removes the
profile and local listening history and revokes the account’s sessions and
receiver key. Activity log entries can retain usernames until they expire.
If you delete your deployment-managed administrator from Account preferences,
Viewer leaves that username reserved while it is still configured. To use it
again, restart once with both variables unset, then configure it again.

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

Forward `/1/` requests and the `Authorization` header to Viewer. Use HTTPS
between Navidrome and the Viewer proxy. The standalone server defaults to
`127.0.0.1:8080`. Compose listens on the container interface and publishes the
port on host loopback. Reserve the container network for trusted services.
[Environment example](.env.example)

### Upgrade from an earlier Viewer release

Stop Viewer and back up the data volume before upgrading. Keep the same
`DATABASE_PATH`. The upgrade migrates each account’s SQLite database when it
first opens. It brings together the main history, prior source databases, and
file history in that account's directory. It keeps existing listen IDs,
timestamps, durations, and cached artwork. Identical legacy IDs are copied once.
Viewer removes retired upstream Basic Auth fields from the main history and
sanitizes any legacy archive copies in the account directory after importing
them. Give Viewer write access to those copies and enough temporary disk space
for SQLite to rebuild them during the upgrade. Navidrome
submissions and file imports both write to the account’s main history.
Rotate any still-valid upstream credentials because older backups can retain them.

For an older single-account installation with history directly at
`DATABASE_PATH`, first create a fresh Viewer account. Stop Viewer. Use a SQLite
client's `.backup` command to copy that original database to
`${DATABASE_PATH}.accounts/<account-id>/history.db`. Copy any old
`.source-<hash>.db` and `.imports.db` archives to that same directory with
the `history.db` prefix. Read the destination ID in
`${DATABASE_PATH}.accounts/accounts.db` with
`SELECT id FROM accounts WHERE username = 'your-viewer-username';`. Ensure
Viewer can write the main history copy, then start Viewer and sign in. Retain the
original files and keep backups private.

### Artwork

Online artwork is optional. When enabled, Viewer queues artwork lookups from
MusicBrainz, Cover Art Archive, Wikidata, and Wikimedia Commons using album
titles, credits, artist names, or public IDs. Cached and uploaded images remain
available with online lookups disabled.

Click an album cover, artist photo, or its placeholder to manage artwork. You
can upload a JPEG or PNG up to 2 MiB, hide an incorrect image, enter the
MusicBrainz release or artist ID, or restore automatic lookup. Automatic photos
include the creator or requested credit, license, and Commons file link.
[MusicBrainz API](https://musicbrainz.org/doc/MusicBrainz_API),
[Cover Art Archive API](https://musicbrainz.org/doc/Cover_Art_Archive/API),
[Wikimedia Commons image metadata](https://www.mediawiki.org/wiki/API:Imageinfo)

## Run the backend locally

Use Go 1.24 or newer from the repository root.

```sh
DATABASE_PATH=./data/dashboard.db LISTEN_ADDR=127.0.0.1:8080 go run ./cmd/dashboard
```

To check the server and exercise the receiver with synthetic listens:

```sh
curl -fsS http://127.0.0.1:8080/api/v1/health
go test ./...
```

The Docker image builds the React frontend and serves it from the same Go process.
See [architecture](docs/architecture.md), the [API contract](docs/openapi.yaml),
[statistics](docs/statistics.md), and [contributing](CONTRIBUTING.md).

## Run the live frontend

Use Node 24 LTS (`web/.node-version`) and run the Go backend as above.

```sh
cd web
npm ci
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

Use Preferences to set the display timezone. Use Navidrome’s settings to manage the receiver connection.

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
Edit profile to update your bio and picture.
Its banner uses cached artwork from your most-played albums in the selected
period, fading to black at the top. Without available artwork, a simple colored
gradient previews the banner with the same fade.

### Public profiles and connections

Profiles start private. In **Preferences → Profile privacy**, turn on **Make my
profile public**, choose which sections to share, and save. Anyone with the link
can open the public view. Turn off the same setting to make the profile private
again. You can use the buttons at the top of Preferences to switch sections or
search for a specific setting.

Find public profiles by username in **Search → Profiles**. Sign in to follow someone. When two
listeners follow each other, they appear in each other's **Friends** lists.
You can view your own connections from **View profile → Your connections**.
Shared connection lists only include public accounts.
