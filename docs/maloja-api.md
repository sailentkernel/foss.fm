# Maloja API used by Viewer

Checked official docs and the `malojaserver` **3.2.9** source distribution from publishing commit `044ad034528db8732c40423d7ff2d65844ab6401`. PyPI attests the archive and its SHA-256, `c5797ce7ea75962f2b5893387f4f3872d306f5625c951747b9f96b21cb2f1b5d`. The repo's `API.md` documents the native prefix and entity shapes. The endpoint definitions and `/api_explorer` docstrings supply details beyond that guide. The sections below describe the checked release. [PyPI source and provenance](https://pypi.org/project/malojaserver/3.2.9/#malojaserver-3.2.9.tar.gz), [official API guide](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/API.md), [native endpoint definitions](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/native_v1.py)

Maloja **3.2.6** uses the same envelope fields for the native readiness and scrobble reads, including the page and page-size echoes. Its album serialization provides title and artist credits.
[3.2.6 native endpoint definitions](https://github.com/krateng/maloja/blob/52aae997fb6b8ad62c65498f4e91e7d65fbe242d/maloja/apis/native_v1.py),
[3.2.6 album serialization](https://github.com/krateng/maloja/blob/52aae997fb6b8ad62c65498f4e91e7d65fbe242d/maloja/database/sqldb.py#L273-L280)

The Go client appends `/apis/mlj_1` to the configured base URL, preserving any deployment path prefix. **Test connection** checks `serverinfo` and requests an unfiltered, zero-based `scrobbles` page with `perpage=1`. A well-formed empty list is healthy. `test` is a separate Maloja operator diagnostic. Go sends optional `MALOJA_BASIC_USER` and `MALOJA_BASIC_PASSWORD` over HTTPS only for the configured environment URL. The browser edits the base URL through Viewer Settings. [API mounting](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/__init__.py#L10-L27), [native read routes](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/native_v1.py#L234-L306)

## `GET /apis/mlj_1/test`

```bash
curl -fsS 'http://127.0.0.1:42010/apis/mlj_1/test'
```

```json
{"status":"ok"}
```

An HTTP 200 with `status: "ok"` shows the native route is reachable. The handler can also test a native scrobbling key through the optional `key` query parameter. A wrong key returns HTTP 403 with `{"status":"error","error":"Wrong API key"}`. Use the unkeyed diagnostic for this read integration. Native scrobbling keys are for submission. [Test handler](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/native_v1.py#L234-L257), [native key handling](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/_apikeys.py#L16-L29)

## `GET /apis/mlj_1/serverinfo`

```bash
curl -fsS 'http://127.0.0.1:42010/apis/mlj_1/serverinfo'
```

```json
{
  "name": "Fixture Maloja",
  "version": ["3", "2", "9"],
  "versionstring": "3.2.9",
  "db_status": {"healthy": true, "rebuildinprogress": false, "complete": true}
}
```

The response has no success `status` field. Read `versionstring` for diagnostics and require boolean `db_status.healthy` and `db_status.complete` to both be true before scanning. The checked release sets `rebuildinprogress` in its rebuild handler and has no corresponding reset on that path, so treat it as diagnostic only. Validate the consumed fields and allow unknown fields. Use committed Viewer checkpoints for Viewer coverage. [Server info handler](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/native_v1.py#L260-L277), [database readiness](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/database/__init__.py#L936-L967), [rebuild handler](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/native_v1.py#L708-L721)

## `GET /apis/mlj_1/scrobbles`

```bash
curl -fsS 'http://127.0.0.1:42010/apis/mlj_1/scrobbles?from=2026/02/11&until=2026/02/11&page=0&perpage=100&reverse=yes'
```

Synthetic response for a source configured with `Europe/Helsinki`:

```json
{
  "status": "ok",
  "list": [
    {
      "time": 1770847199,
      "track": {"title": "Quiet Relay", "artists": ["Glass Harbor"], "album": null, "length": 210},
      "duration": null,
      "origin": "client:fixture"
    },
    {
      "time": 1770760800,
      "track": {
        "title": "Paper Satellites",
        "artists": ["Glass Harbor", "North Circuit"],
        "album": {"albumtitle": "Folded Maps", "artists": ["Glass Harbor", "North Circuit"]},
        "length": 180
      },
      "duration": 120,
      "origin": "client:fixture"
    }
  ],
  "pagination": {"page": 0, "perpage": 100, "next_page": null, "prev_page": null}
}
```

| Field | Viewer use |
| --- | --- |
| `status`, `list` | Require `"ok"` and an explicit JSON array, which may be empty. |
| `pagination.page`, `pagination.perpage` | Require echoes of the requested zero-based index and page size. `next_page` and `prev_page` are upstream links used only as hints when reading responses manually. |
| `time` | Required whole UTC epoch seconds. Validate against the requested source-local range in UTC and expose as `played_at` in RFC 3339 UTC. |
| `track.title`, `track.artists` | Require a nonblank title and at least one nonblank credited artist. The array must contain strings. See the normalization rules in [statistics](statistics.md#identity-and-credits). |
| `track.album.albumtitle`, `track.album.artists` | Use the optional title as `album`. A missing, null, or blank title becomes `null`. Use the album artist credits as artwork evidence. |
| `track.album.musicbrainz_release_id` | Optional release identifier from a compatible upstream extension. Stock Maloja album serialization supplies the title and credits. Viewer also accepts a local MusicBrainz ID pin. |
| `duration` | Use the optional per-listen seconds as `duration_seconds`. Missing, null, or negative means unknown. Zero is known. |
| `track.length` | Use positive integer seconds as `track_length_seconds`. Track length is distinct from listened duration and only supplies an estimate when no recorded duration exists. |
| `origin`, extra fields | Ignore. |

Reject wrong types in required fields and in recorded duration. Ignore malformed optional track lengths. Validate every row before committing the window. The serializer emits no scrobble ID. The checked SQLite implementation uses a timestamp primary key internally, a detail that can differ across instances or releases. Viewer supports several rows at the same second. [Upstream row serialization](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/database/sqldb.py#L245-L281), [upstream schema](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/database/sqldb.py#L33-L43)

### Filters, order, and pagination

| Interface | Date inputs | Paging and order |
| --- | --- | --- |
| Maloja native `scrobbles` | Use `from` and `until` with `YYYY/MM/DD` in Maloja's configured timezone. Both dates are inclusive. `since`/`start`, `to`/`end`, and `in`/`within`/`during` are upstream forms available in the checked parser. | Send explicit zero-based `page`, `perpage=100`, `reverse=yes`. The checked build sorts newest first for `yes`, oldest first for `no`, and newest first by default. |
| Viewer `/api/v1/listens` and statistics | `start_date` is inclusive and `end_date` is exclusive. Use `YYYY-MM-DD`. The optional `timezone` accepts IANA timezones and fixed offsets and defaults to `UTC`. | History uses `limit`, `cursor`, and optional `q` against SQLite. See [OpenAPI](openapi.yaml) for each route. |

Upstream converts the start to local midnight and the last day to the next local midnight minus one second. The database query includes both resulting seconds. The parser accepts calendar units and relative names such as `today`. Send explicit day bounds for scans so each page uses the same range. Epoch seconds and RFC 3339 are outside the checked parser's range syntax. Match the upstream `MALOJA_LOCATION_TIMEZONE` when set, otherwise match its `MALOJA_TIMEZONE` fixed UTC offset. [URI argument parsing](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/malojauri.py#L45-L79), [range parsing and timezone conversion](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/malojatime.py), [inclusive database filter](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/database/sqldb.py#L980-L1005)

In the checked version, the list handler reads the first `(page + 1) * perpage` rows in the chosen order and slices away the preceding pages. The native default is unpaged with page index `0`, and `max` is a legacy page-size argument. `next_page` appears as a link on a full page even when the following page is empty. `prev_page` is a link above page `0`. The links may rewrite the date query using equivalent upstream aliases. Build the next request from the same original bounds and next numeric page index. Stop on a successful short or empty page. The checked source orders by timestamp only and exposes neither a snapshot token nor a scrobble ID that could break ties. Ordering of equal timestamps and consistency across mutable pages remain unverified. [Pagination fields](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/native_v1.py#L201-L222), [offset behavior](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/database/__init__.py#L334-L360)

### Error handling

Maloja can respond with HTTP 503 and a structured error when its database is unavailable. This is a synthetic example with shortened text. A proxy can also return HTTP 401 or 403, a login redirect, or an HTML error page. [Native error mapping](https://github.com/krateng/maloja/blob/044ad034528db8732c40423d7ff2d65844ab6401/maloja/apis/native_v1.py#L40-L135)

```json
{"status":"error","error":{"type":"server_not_ready","value":"db_upgrade","desc":"Database upgrade in progress."}}
```

Use a bounded HTTP client with a 10-second deadline per request, an 8 MiB response limit, and redirects disabled. A request must return 200 and the expected JSON shape for that route. A 200 with a failure envelope, malformed or truncated JSON, incorrect paging metadata, or an out-of-window row fails the attempt. Apply the same handling to proxy errors and expose only the dashboard's sanitized sync error. Keep credentials, headers, and response bodies out of logs and dashboard payloads. [Sync retries](sync.md#checkpoints-failure-and-restart)

## Confirm on the installed instance

- Record the exact version from `serverinfo`, the base path, and proxy authentication from the Go host or container. Confirm the read routes and check the instance's `/api_explorer` for differences.
- Confirm the effective source timezone with the operator and test a day boundary, including a DST transition if applicable. Check that a listen at the first midnight is included, the final second is included, and the following midnight is excluded. Use a synthetic fixture instance for controlled boundary records.
- On a populated window, compare page `0` and `1` with a small `perpage`, then confirm that `perpage=100` is honored. Check `reverse=yes`, the `pagination` echoes, the terminal page, and missing metadata shapes. Any mismatch needs a documented adapter change plus fixtures before enabling scheduled sync on that instance.
- Agree on the oldest date to import. The native routes used here supply no declaration of a complete history start or an instance identity that the Viewer can use to validate a replacement server.

## History and artwork lookups

For a blank import floor, Viewer requests the oldest row with `page=0&perpage=1&reverse=no`. On upgrade, it also uses the `tracks` catalog once to recover available lengths for already imported plays, keeping their existing IDs and recorded durations.

With online artwork on, Viewer searches Maloja for the exact artist name or the album title and artist credits. It caches valid JPEG and PNG images served by that Maloja origin, including custom images and its proxy cache. Viewer does not forward its Maloja credentials to external image redirects. The public provider fallback runs if Maloja has no usable image. [Maloja search endpoint](https://github.com/krateng/maloja/blob/master/maloja/apis/native_v1.py#L666-L715)
