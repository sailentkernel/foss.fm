# foss.fm

A self-hosted dashboard for your listening history. Connect Navidrome for new
plays or import an export to see your existing history. foss.fm stores each
account’s history in SQLite.

![foss.fm Overview with play counts, album covers, and daily activity from sample listening history](docs/images/overview.webp)

[Docker Compose](#docker-compose) · [Run from source](#run-from-source) ·
[Connect Navidrome](#connect-navidrome) · [Import past plays](#import-past-plays) ·
[LDAP sign-in](#ldap-sign-in)

## Docker Compose

Install Docker with Compose. Run these commands on the machine that will host
foss.fm.

```sh
git clone https://github.com/sailentkernel/foss.fm.git
cd foss.fm
docker compose up -d --build
```

Open [http://localhost:8080](http://localhost:8080), choose **Create an account**,
and sign in. The default setup is accessible from the Docker host. For access
from another machine, choose [private HTTP](#private-http) or [HTTPS](#https).

```sh
docker compose logs -f dashboard  # Follow server logs
docker compose stop              # Stop foss.fm and keep its data
docker compose up -d             # Start it again
```

Compose stores accounts, history, and artwork in the `dashboard-data` volume.
Keep that volume when updating. `docker compose down -v` deletes it.

### Use a .env file

For the default setup you can skip this step. To configure an administrator,
network access, or LDAP, create a local file from [.env.example](.env.example) if you don’t
already have one, uncomment the settings you need, and recreate the container.

```sh
test -e .env || cp .env.example .env
# Edit .env before running this command.
docker compose up -d
```

Compose reads `.env` from the project directory. To use a different file, run
`docker compose --env-file .env.production up -d` with that file in place.
See [Compose environment files](https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/#env-file).
Compose sets the container’s database path to `/data/dashboard.db` and its
listen address to `:8080`. Set `VIEWER_PORT` to change only the published port.
With no overrides Compose binds to `127.0.0.1:8080`. The health check tests
database readiness inside the container. Check its status with `docker compose ps`.

### Private HTTP

Put these lines in `.env`, using the Docker host’s LAN address and a free port.
Run `docker compose up -d --build` and open the exact URL in `VIEWER_PUBLIC_ORIGIN`.

```dotenv
VIEWER_BIND_ADDRESS=192.168.100.164
VIEWER_PORT=8081
VIEWER_PUBLIC_ORIGIN=http://192.168.100.164:8081
```

For **Tailscale**, use the server’s own tailnet address in both places.

```dotenv
VIEWER_BIND_ADDRESS=100.80.10.2
VIEWER_PORT=8081
VIEWER_PUBLIC_ORIGIN=http://100.80.10.2:8081
```

For IPv6 use brackets, e.g. `VIEWER_BIND_ADDRESS=[fd12::2]` and
`VIEWER_PUBLIC_ORIGIN=http://[fd12::2]:8081`. For private DNS, keep the IP
binding and use the exact browser origin, e.g. `http://music.home.arpa:8081`.
Single-label names starting with a letter and names ending in `.lan`, `.local`,
`.home.arpa`, `.internal` or `.ts.net` are supported. Point the name at your
private address. Only one browser origin is accepted, without a trailing slash.
For a source install set `LISTEN_ADDR` to the desired address and port instead
of the two Compose bind variables.

HTTP accepts direct clients on loopback, RFC 1918 networks, IPv6 ULAs and
`100.64.0.0/10`. That shared range alone does not authenticate Tailscale users.
Restrict access with your firewall or tailnet policy. Do not forward the port
to the internet or list direct clients as trusted proxies. NAT can hide client
addresses. **HTTP exposes passwords, sessions, listens and API keys to anyone
able to intercept traffic and allows tampering.** Use HTTPS on untrusted
networks. HTTP uses a host-only HttpOnly cookie. HTTPS adds Secure and the
`__Host-` prefix. Sign in again after changing hosts or schemes.

## Run from source

Use the latest Go 1.26 patch or newer and Node.js 24 or newer. From the repository root, build
the web app and start foss.fm with a project-local database.

```sh
(cd web && npm ci && npm run build)
DATABASE_PATH=./data/dashboard.db go run ./cmd/dashboard
```

Open [http://localhost:8080](http://localhost:8080). Start Go from the
repository root so it can find `web/dist`.

To use `.env` with Go, load it in your shell first. The server reads exported
environment variables. Use a shell-compatible file you control.

```sh
test -e .env || cp .env.example .env
(
  set -a
  . ./.env
  set +a
  go run ./cmd/dashboard
)
```

### Frontend development

In one terminal, run the Go backend from the repository root.

```sh
DATABASE_PATH=./data/dashboard.db go run ./cmd/dashboard
```

In another terminal, run Vite.

```sh
cd web
npm ci
npm run dev
```

Open [http://localhost:5173](http://localhost:5173). Vite reloads the frontend
and proxies API calls to Go on `127.0.0.1:8080`. Keep that backend address for
this setup and use local HTTP settings.

## Connect Navidrome

1. Set these variables on the **Navidrome server** and restart or recreate its
   service. The base URL must be reachable **from Navidrome** and end in `/1/`.

   ```dotenv
   ND_LISTENBRAINZ_ENABLED=true
   ND_LISTENBRAINZ_BASEURL=https://fossfm.example.com/1/
   ```

   For direct private HTTP set `VIEWER_LISTENBRAINZ_HTTP_CIDRS` in **foss.fm’s**
   `.env` to Navidrome’s source address as seen by foss.fm, then run
   `docker compose up -d`. For example, allow `192.168.100.20/32` and set
   `ND_LISTENBRAINZ_BASEURL=http://192.168.100.164:8081/1/` on Navidrome.
   Use a tailnet address such as `100.80.10.3/32`, an IPv6 `/128`, or a private
   bridge address such as `172.20.0.10/32` as appropriate. On a shared Docker
   network Navidrome can use `http://dashboard:8080/1/`. Prefer stable individual
   addresses. A gateway or subnet may authorize multiple clients.

   The dashboard origin does not authorize scrobbles. Every submission needs
   an API key. HTTP through a forwarding proxy is rejected. Without a configured
   origin direct loopback works by default. When setting an origin, explicitly
   include any local Navidrome source (e.g. `127.0.0.1/32` for direct Go).
   For HTTPS, use the proxy instructions below.

2. In foss.fm, open **Preferences → Navidrome**, select **Generate API key**,
   and use the copy button next to the key. If your browser disables clipboard
   access over HTTP, show the key and copy it manually.
3. In the listener’s Navidrome **Personal Settings**, enable **Scrobble to
   ListenBrainz**, paste the foss.fm key, and save. Repeat for each listener,
   using their own foss.fm key.
4. Play a track long enough for Navidrome to scrobble it. Look for the play
   under **Recently played** in foss.fm. If linking fails, check the URL from
   the Navidrome server and confirm you copied the active key.

![foss.fm’s Navidrome preferences showing the ListenBrainz URL and buttons to generate, reveal, copy, and delete API keys](docs/images/connect-navidrome.webp)

Generating a key keeps your existing keys active. In **Preferences → Navidrome**,
use the eye icon to show or hide a key and the trash icon to delete it. Keys
created before key reveal was available still work and can be deleted here.
Generate a new key if you need to copy one of those values, then update Navidrome.
See [Navidrome’s scrobbling guide](https://www.navidrome.org/docs/usage/features/scrobbling/).

<details>
<summary>Rotate or revoke all keys from the server</summary>

```sh
docker compose exec -T dashboard /app/dashboard token rotate --account USERNAME
docker compose exec -T dashboard /app/dashboard token revoke --account USERNAME
```

For a local Go install, use `go run ./cmd/dashboard` in place of
`docker compose exec -T dashboard /app/dashboard`. Use the same
`DATABASE_PATH` as the running server. Rotation replaces all keys for the account
with one new key and prints it.

</details>

## Import past plays

Go to **Preferences → Listening history**, select one or more files, and click
**Import files**. Each file can be up to 48 MiB.

| Export | File to select |
| --- | --- |
| Maloja backup (Linux server) | `state/malojadb.sqlite` from the extracted backup |
| Maloja JSON | The JSON file from `maloja export` |
| Last.fm | A listening history CSV |
| Spotify | Streaming history JSON or the ZIP containing it |

![Listening history preferences with the file picker and Import files button](docs/images/import-history.webp)

Open **Overview** and choose **Lifetime** to see older imports. File imports
skip matching plays already in your history. Navidrome sends new scrobbles
after linking. Use an import to bring in earlier plays.

Navidrome usually sends track length, so foss.fm marks those listening-time
totals as approximate. Plays without duration still count. A collaboration
adds one play to the overall total and one to each credited artist.

## Export or correct listening history

Open **History** and choose **Export CSV** or **Export JSON** to download every
play matching your current date range and search. For your full history, use
the export buttons under **Preferences → Listening history**. Exports include
UTC timestamps and artist credits.

Choose **Edit play** next to a track in **History** to correct its details or
delete that individual play. The correction updates your listening totals and
charts, and the play's timestamp is entered in UTC.

## Explore the dashboard

**Search** finds artists, albums, and tracks in your history. **Labs** includes
activity charts, artist comparisons, and an album quilt you can export as a PNG.
Use **Preferences → Appearance** to switch between Material You, Classic, and
Studio. You can set your display timezone under **Listening history**.

An administrator can enable **Online artwork** in **Administration → Server settings**.
It starts off. Turning it off stops external artwork requests, and saved images
and uploads remain visible.

**Fetch all artwork** queues unresolved covers and photos across active accounts,
including items nobody has opened yet. On-screen artwork and the most-played
parts of each library have priority. **Stop fetch** pauses the shared queue,
and **Resume fetch** continues the same scan, even after a restart. Progress
shows which entries had no match and which are waiting to retry. An upgrade
makes unresolved automatic entries eligible for the new lookup order and
preserves uploads, hidden artwork, and MusicBrainz pins.

- **Artist photos** use a known Wikidata link or an exact Wikidata name or alias
  match, constrained by a known artist MBID when available. Automatic matches
  require a musician or group with corroborating catalog data and reject
  ambiguous names. Wikimedia Commons supplies the photo, credit, license,
  and file link. TheAudioDB can supply a photo for an eligible artist, including
  after a Wikidata miss. MusicBrainz relationships are the final fallback.
  [Wikidata API](https://www.mediawiki.org/wiki/Wikibase/API/en) ·
  [Commons reuse and attribution](https://commons.wikimedia.org/wiki/Commons:Reusing_content_outside_Wikimedia)
- **Album covers** try Cover Art Archive directly when the release MBID is already
  verified. Otherwise, configured ListenBrainz metadata can find a release from
  a representative track in covered history. foss.fm checks the recording,
  release title, and release artist credit before trying that ID with Cover Art
  Archive. Then it tries configured TheAudioDB and Fanart.tv where the album
  can be identified. MusicBrainz text search is reserved for albums still lacking
  a verified release ID. MusicBrainz metadata can also identify verified release
  groups and alternate editions for the remaining cover lookups.
  [Cover Art Archive API](https://musicbrainz.org/doc/Cover_Art_Archive/API) ·
  [Cover Art Archive policy](https://musicbrainz.org/doc/Cover_Art_Archive) ·
  [MusicBrainz API limits and usage](https://musicbrainz.org/doc/MusicBrainz_API)

Provider pacing and cooldowns are shared by all accounts on the instance.
A rate limit delays lookups that still need that provider while other work
continues. Retries honor provider headers such as `Retry-After` and ListenBrainz's
rate-limit reset. Genuine misses are cached for three days. Timeouts and service
errors get their own retry schedule. Artist photos stay fresh for 180 days and
remain visible with their saved attribution during background refreshes, even if
a refresh fails. Downloaded images have a separate 512 MiB allowance per library,
subject to available space on the data volume.

Optional credentials go in the server environment or Compose `.env` file.
Unconfigured providers are skipped.

| Setting | Credential and use |
| --- | --- |
| `VIEWER_ARTWORK_LISTENBRAINZ_TOKEN` | Use a [ListenBrainz.org user token](https://listenbrainz.org/settings/) authorized for metadata lookup. Requests send the artist, track and album tags from one representative listen, without timestamps or foss.fm account identifiers. The keys generated by foss.fm for incoming scrobbles stay local. [Lookup API](https://listenbrainz.readthedocs.io/en/latest/users/api/metadata.html#get-1-metadata-lookup) · [ListenBrainz terms](https://listenbrainz.org/terms-of-service/) |
| `VIEWER_ARTWORK_AUDIODB_KEY` | Use a TheAudioDB key for your usage tier. The free development key is `123` and allows 30 requests per minute. foss.fm stores TheAudioDB as the image source. [API and limits](https://www.theaudiodb.com/free_music_api) · [TheAudioDB terms](https://www.theaudiodb.com/docs_terms_of_use.php) |
| `VIEWER_ARTWORK_FANART_KEY` | Use a Fanart.tv project key authorized for your instance. Album lookup uses the MusicBrainz release-group ID. [Project keys](https://fanart.tv/get-an-api-key/) · [Fanart.tv API](https://api.fanart.tv/) · [Fanart.tv terms](https://fanart.tv/terms-and-conditions/) |


![Labs with the album quilt preview, activity history, and artist velocity](docs/images/labs.webp)

## Server settings

| Variable | What it controls |
| --- | --- |
| `DATABASE_PATH` | Go’s data path prefix. Default `/data/dashboard.db`. Use `./data/dashboard.db` for a project-local install. Compose fixes this at `/data/dashboard.db` inside the container. |
| `LISTEN_ADDR` | Go’s bind address. Default `127.0.0.1:8080`. Compose fixes this at `:8080` inside the container. |
| `VIEWER_ADMIN_USERNAME` | Username to manage as the instance administrator. Optional. |
| `VIEWER_ADMIN_PASSWORD` | Set a password to create the administrator or change its password. Leave it empty to retain an existing active account’s password. |
| `VIEWER_BIND_ADDRESS` | Compose host IP (default `127.0.0.1`). |
| `VIEWER_PORT` | Compose host port (default `8080`). |
| `VIEWER_PUBLIC_ORIGIN` | Browser-facing private HTTP or HTTPS origin, for example `https://fossfm.example.com` without a trailing slash. Leave it empty for local HTTP. |
| `VIEWER_TRUSTED_PROXIES` | Comma-separated CIDRs of proxies authorized to set forwarding headers. |
| `VIEWER_LISTENBRAINZ_HTTP_CIDRS` | Comma-separated CIDRs for direct ListenBrainz HTTP clients on loopback or private networks. Use narrow ranges or individual source addresses. Connections from trusted proxies require HTTPS. |

### Administrator

Set both admin variables to create a new admin. To promote an active local
account and keep its password, set only its username. Restart foss.fm, sign in,
and open `/admin` to manage accounts, sign-ups, artwork jobs, and the activity log.
Changing the password ends existing admin sessions. Removing both variables and
restarting disables the managed admin account.

### LDAP sign-in

LDAP is off by default. To enable it, set `VIEWER_LDAP_URL` and
`VIEWER_LDAP_BASE_DN` in your `.env` file. Add search account credentials if
your directory requires them. With Docker Compose, run `docker compose up -d`
to recreate the service. When running from source, export the same variables
and restart foss.fm.

```dotenv
VIEWER_LDAP_URL=ldaps://ldap.example.com
VIEWER_LDAP_BASE_DN='ou=people,dc=example,dc=com'
VIEWER_LDAP_BIND_DN='cn=fossfm,ou=services,dc=example,dc=com'
VIEWER_LDAP_BIND_PASSWORD='replace-with-your-search-account-password'
```

| Variable | What it controls |
| --- | --- |
| `VIEWER_LDAP_URL` | LDAP server address. Use `ldaps://` for direct TLS (default port 636) or `ldap://` to require StartTLS (default port 389). Leave it unset to disable LDAP. |
| `VIEWER_LDAP_BASE_DN` | Base distinguished name for the subtree containing users. Required when LDAP is enabled. |
| `VIEWER_LDAP_BIND_DN`, `VIEWER_LDAP_BIND_PASSWORD` | Credentials for a read-only search account. Leave both unset for anonymous searches. |
| `VIEWER_LDAP_USER_ATTRIBUTE` | Attribute matched against the entered username. Defaults to `uid`. For Active Directory, use `sAMAccountName`. |
| `VIEWER_LDAP_ID_ATTRIBUTE` | Unique, immutable attribute that the search account must be able to read. Defaults to `entryUUID`. For Active Directory, use `objectGUID`. |
| `VIEWER_LDAP_USER_FILTER` | Optional LDAP filter that further limits eligible entries, e.g. `(objectClass=inetOrgPerson)`. |

foss.fm verifies the directory’s TLS certificate. For a private CA, make the
CA bundle available to foss.fm and set `SSL_CERT_FILE` in the server
environment. In Docker, mount the bundle into the container and set
`SSL_CERT_FILE` to that path using a Compose override.

Directory users choose **Sign in** and enter their directory username and
password. Usernames are lowercased and must be 3–32 characters, starting
with a letter or number and using letters, numbers, dots, underscores or
hyphens. The first successful LDAP sign-in creates a foss.fm account if
registration is open. Later sign-ins use the directory entry’s stable ID.
If the directory username changes, the user signs in with the new name and
keeps their original foss.fm profile and history.

Existing local accounts keep their passwords and take precedence over LDAP
for matching usernames. The deployment-managed administrator uses a local
account. foss.fm stores no users’ LDAP passwords.

**Admin → Server settings → LDAP access checks** is enabled by default. foss.fm
verifies the stable LDAP ID when a directory account uses an existing browser
session or ListenBrainz key. A confirmed missing or ineligible account loses its
sessions and keys. If LDAP cannot be reached or checked, existing LDAP
credentials are temporarily rejected. Local accounts continue to work.

The search account must be able to read the stable ID and account status.
foss.fm checks Active Directory’s disabled flag and `nsAccountLock` when the
directory returns those attributes. For other directory policies, set
`VIEWER_LDAP_USER_FILTER` so ineligible accounts are excluded from searches.
When access checks are off, directory changes take effect at the next sign-in.
Administrators can ban an account in foss.fm to revoke its sessions and keys
immediately.

### HTTPS

Example `.env` for a proxy connecting from the Docker bridge gateway
(replace the address with your actual proxy source and run `docker compose up -d`).

```dotenv
VIEWER_PUBLIC_ORIGIN=https://fossfm.example.com
VIEWER_TRUSTED_PROXIES=172.20.0.1/32
```

Terminate HTTPS at a reverse proxy and set the public origin and the CIDRs of
the proxies foss.fm will receive connections from. A proxy connecting from
IPv4 loopback on a direct Go install can use `127.0.0.1/32`. For Compose, use
the actual source address or subnet foss.fm sees inside the container.

Forward all paths to foss.fm, including `/1/`, and pass through the
`Authorization` header. Preserve the public `Host`, set a single
`X-Forwarded-Proto: https` value, and replace incoming `X-Forwarded-For` at
the edge with the client address. Trusted inner proxies can then append their
peer addresses. If the proxy limits request size, allow 48 MiB for history uploads.
Keep the backend reachable only by the proxy and trusted services.

### Back up and upgrade

Stop foss.fm and back up the full Docker data volume or, for a Go install, the
files at `DATABASE_PATH` and the adjacent `${DATABASE_PATH}.accounts/`
directory. Start the new version with the same path or volume. Use one foss.fm
process per SQLite data directory.

The accounts directory includes `listenbrainz.key` once an API key has been
generated. Keep it with your backup so foss.fm can reveal and copy your keys.

Keep the same checkout directory, Compose project name and `.env` so Compose
uses the existing volume. If you previously edited Dockerfile or compose.yaml,
back up both and `.env` outside the checkout, transfer your port settings to
`.env` and restore the tracked files before pulling. For routine updates run

```sh
git pull --ff-only
docker compose up -d --build
```

<details>
<summary>Upgrade a legacy single-account installation</summary>

If your history lives directly at `DATABASE_PATH`, create a foss.fm account
first and stop the server. Find the account ID in
`${DATABASE_PATH}.accounts/accounts.db` with
`SELECT id FROM accounts WHERE username = 'your-fossfm-username';`.
Use SQLite’s `.backup` command to copy the original database to
`${DATABASE_PATH}.accounts/<account-id>/history.db`. Copy any
`.source-<hash>.db` and `.imports.db` archives into that directory, renaming
their prefix to `history.db`.

Ensure foss.fm can write the copies and has space for SQLite to rebuild them.
Start foss.fm and sign in to migrate the history and artwork. Keep the original
backup private and rotate any still-valid upstream credentials it contains.

</details>

## Checks and API reference

```sh
curl -fsS http://127.0.0.1:8080/api/v1/health
go test ./...
go vet ./...
(cd web && npm ci && npm test && npm run build)
```

[OpenAPI](docs/openapi.yaml) covers receiver requests, statistics, and the rest
of the HTTP API. When retrying a failed receiver batch, resend the same
payload. foss.fm matches plays by timestamp and recording within each account.
Overlap between receiver submissions and file imports can count twice.

After changing the API spec, run `npm run api:types` in `web/` to regenerate
the TypeScript declarations.
