# Architecture

Navidrome pushes ListenBrainz events to Go. Go validates a per-account token
against the account database. Completed plays and their metadata are written
transactionally to that account's SQLite history. The React and TypeScript
client reads history, statistics, artwork, and preferences through the
same-origin JSON API.

| Component | Responsibility |
| --- | --- |
| `cmd/dashboard` | Serve the dashboard and manage tokens from the command line |
| `internal/httpapi` and `internal/listenbrainz` | Receive scrobbles, validate the protocol, and serve the browser API |
| `internal/accounts` | Accounts, browser sessions, receiver token hashes, and artwork job state |
| `internal/viewer` | Open and migrate each account's local store and bound the number of open databases |
| `internal/store` and `migrations` | Listening history, aggregated statistics, temporary playing status, and artwork cache |
| `web` | React client and its existing dashboard views |

`DATABASE_PATH` sets the installation path prefix. Files under
`${DATABASE_PATH}.accounts/` include the account database and private history
directories. Preserve that directory and the original database files when
upgrading. The app can read migrated history regardless of Navidrome availability.
Schedule gaps and plays from before linking are only available if explicitly
imported or already stored.

Artwork lookups are optional and run through a shared worker pool.
The dashboard reads local data revisions and coverage through
`/api/v1/history/status`. The Navidrome panel in Preferences uses the browser
session to manage the account’s receiver token.

[Set up and upgrade](../README.md#set-up-viewer) ·
[ListenBrainz receiver](listenbrainz.md) · [Dashboard API](openapi.yaml)
