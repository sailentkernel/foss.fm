# ListenBrainz receiver

Navidrome sends requests to Viewer when a user starts or scrobbles a track.
Follow the [linking instructions](../README.md#link-navidrome) to configure its
base URL and issue a token. Viewer supports the ListenBrainz scrobbling
protocol and exposes account history through its dashboard API. ListenBrainz
community services such as public recommendations, playlists, and feedback
are outside the receiver API.

## Requests

Use `Authorization: Token <token>` for receiver calls. Viewer accepts the
header form of authentication and keeps tokens out of URLs and logs. A token
belongs to one Viewer account, independently of the name in Navidrome. Token
rotation replaces the account's hash in one SQLite statement. Revocation and
rotation take effect for subsequent authentication. An already authenticated
request may finish.

- `GET /1/validate-token` returns HTTP 200 with `code`, `message`, and
  `valid`, plus the Viewer's `user_name` when valid. A missing token returns
  HTTP 400.
- `POST /1/submit-listens` accepts `application/json`, including a charset.
  `single` has one completed listen and `import` has up to 1,000. Both need
  integer Unix timestamps in seconds and `track_metadata` with `track_name`
  and `artist_name`. Additional track metadata is saved with each listen.
  The request limit is 10,240,000 bytes, and each listen is limited to
  10,240 bytes. Successful submissions return `{"status":"ok"}`.
  Viewer processes two submissions at a time and returns HTTP 503 with
  `Retry-After` if a submission slot stays busy. It returns HTTP 507 when
  the account or data volume lacks storage for the write.
- `playing_now` accepts one track without `listened_at`. It sets a separate
  temporary status for the account and cannot change play counts, duration
  totals, coverage, or the history revision. It expires after the track
  length, or after five minutes if the length is unknown.
  `?return_msid=true` returns a recording MSID if supplied, or a stable
  local recording ID.
- `GET /1/user/<username>/playing-now` reads that account's temporary status
  and requires its token. `POST /1/playing-now/delete` clears it. An optional
  JSON `client` string limits deletion to that submission client.
- In Preferences, the Navidrome panel manages the signed-in account’s API key.
  The same-origin `GET /api/v1/listenbrainz/token` returns only its active
  status. `POST` generates or replaces the key, and `DELETE` revokes it.
  The generation response contains the new key once and uses `Cache-Control: no-store`.
  The account comes from the Viewer session.

[ListenBrainz core API](https://listenbrainz.readthedocs.io/en/latest/users/api/core.html) ·
[Submission JSON reference](https://listenbrainz.readthedocs.io/en/latest/users/json.html)

## Retries and repeat plays

Viewer validates the entire batch before writing. The listens, artist credits,
and history revision commit in one transaction. A retry after a failed or
interrupted write can safely submit the same payload again.

A completed event is identified within its Viewer account by `listened_at` and
the recording. Viewer uses a valid recording MBID when present. Otherwise it
uses the trimmed track title, canonical artist names, and trimmed release name.
Changes in transport metadata, token rotation, and arrival as either `single`
or `import` do not affect this identity. Viewer retains the first accepted
metadata for each occurrence. Replays at different timestamps and different
recordings at the same timestamp are distinct. Batch imports can represent
multiple matching events in a second. Viewer retains the largest multiplicity
seen in a single batch so an identical, reordered, or overlapping retry cannot
increase it. Two same-recording events sent separately with the same timestamp
are indistinguishable from a retry. Previously stored rows and file
imports keep their own identities, so overlap across sources can count twice.

## Playback time

`additional_info.duration_played_ms` (or `duration_played` in seconds)
records actual playback. `duration_ms` (or `duration` in seconds) is full
track length and can contribute an estimate only when actual playback is
missing. Milliseconds take precedence when both unit variants are supplied.
A reported playback time of zero is valid. A zero full track length is treated
as unknown. Exact values are stored in milliseconds. The existing dashboard API
uses whole seconds and rounds the sums after aggregation.

Navidrome's built-in ListenBrainz integration ordinarily sends `duration_ms`
without elapsed time. The viewer can estimate the amount of music represented by
those scrobbles. Exact time for those plays requires a submission client that
provides elapsed playback. [Navidrome payload implementation](https://github.com/navidrome/navidrome/blob/master/adapters/listenbrainz/agent.go)
