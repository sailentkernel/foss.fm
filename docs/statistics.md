# Statistics and listening history

All results are calculated from committed Viewer rows within the selected period. Go applies the date filter once per request. SQLite counts the matched rows and Go returns the selected range and its coverage with the data. Field names and payloads live in [OpenAPI](openapi.yaml).

## Identity and credits

- One stored listen counts as one play. Include short listens and listens with missing duration. Keep plays in the same second when the importer observes distinct rows or matching multiplicities. [Row identity](sync.md#row-identity-and-duplicate-handling)
- Trim leading and trailing Unicode whitespace from track titles, artist names and album titles. Preserve case, accents and internal spacing. Drop blank credits, remove exact duplicates, and sort the remaining names by UTF-8 byte order. A row with no remaining credits or a blank title fails window validation. Display and count these canonical names. An empty album becomes null.
- A track is the exact trimmed `title` and the canonical set of credited `artists`. Use the tuple `[title, artists]` as its grouping key. Album and duration can distinguish listen rows but do not split track rankings. Count each distinct track key once for `unique_tracks`. Different spellings remain distinct until corrected at the source and rescanned.
- Give each distinct credited artist one full play for a collaboration. The same listen still adds one to the overview `plays` and to its track's count. Artist counts can sum to more than total plays. `unique_artists` counts the distinct credited names. Use the credits returned on the track as supplied by Maloja after normalization.
- Return the top `limit` artists and top `limit` tracks separately, both by descending `plays`. Ties use UTF-8 byte order of names for artists, then for tracks compare title followed by the canonical artist list lexicographically, with the shorter list first when it is a prefix. Ranking position is the one-based position in each returned array.
- History searches the literal trimmed `q` substring against title, album or any single credited artist. Compare Unicode simple lowercase forms of the full query and the field, with accents preserved. Treat `%` and `_` literally. An empty query matches all rows within the date filter. Search preserves the history sort order and counts a listen once even when several fields match.
- Library Search matches the selected entity name or title across all committed history. It returns distinct artists, albums, or tracks and their imported play counts. Use the type filter and sort by play count or name.
- Artist Velocity groups plays into cumulative daily counts for up to three artists. It uses the selected display timezone and a date window of up to 366 days.

## Days and coverage

Use `start_date` (inclusive) and `end_date` (exclusive) at midnight in the selected `timezone`. Default to `UTC` and use the last 30 completed local dates for statistics when the request omits dates. Use local calendar arithmetic for edges and buckets, so a DST day can have 23 or 25 hours. For a timezone that skips an entire civil date, that date has an empty interval. Bucket each row by the local date of `played_at`, counting it wholly in that bucket. If clocks roll back across midnight, activity counts every UTC interval of each requested date and checks coverage across those intervals. The echoed range still uses the first midnight boundaries. Keep UTC in stored and wire timestamps.

The API returns `coverage.covered_from` and `coverage.covered_to` as global UTC bounds of the contiguous interval scanned by Viewer. Use their intersection with the selected range to label results. A scanned range can be empty. A range outside those bounds has unknown history. Coverage records successful scans and still has the [upstream consistency limits](sync.md#row-identity-and-duplicate-handling).

Daily activity includes one bucket per requested local date in ascending order. A bucket with its entire real interval covered is `scanned`, including a scanned date with `plays: 0`. A date with some coverage is `partial` and reports the play count of the covered portion, possibly zero. A date without coverage is `unscanned` and has `plays: null`. An empty civil date counts as `scanned` with zero plays if its collapsed boundary is within the coverage bounds, including either edge. When a chart shows the most recent source data, `covered_to` indicates how much of the current day has been scanned and sync status provides the last successful refresh time.

Lifetime uses the entire committed import, including the current partial day when covered. Older plays can still be pending during backfill. Overview, rankings and history accept multi-year ranges; activity charts and comparisons remain bounded to 366 dates. The week chart requests just the visible week, and Lifetime has no preceding period.

## Durations and period comparisons

`known_duration_seconds` sums the nonnegative durations recorded for listens, capped at the maximum signed 64-bit integer (9,223,372,036,854,775,807). `plays_with_duration` counts those values, including recorded zero. `plays_without_duration` counts missing values. For plays without recorded duration, add positive full track lengths from Maloja separately as `estimated_duration_seconds` and count those plays in `plays_with_estimated_duration`. The UI adds the two sums, marks the result approximate when estimates contribute, and discloses plays for which both values are missing. Recorded zero still takes precedence over an estimate.

Compare `start_date` through `end_date` against the immediately preceding range with the same number of local calendar days, using the same timezone and a single read transaction. The intervals are adjacent and disjoint. Return the same totals for both periods. Compute `play_delta` as current plays minus previous plays. `play_delta_pct` is `100 × play_delta / previous plays`, rounded to two decimal places with halves away from zero, or null when the previous play count is zero. Both deltas are null unless the entire span of both periods is within saved coverage. The UI can still show observed counts and which period was only partially scanned.

## Shared synthetic dataset

Use `Europe/Helsinki` and a saved scanned interval `[2026-02-07T22:00:00Z, 2026-02-13T22:00:00Z)`, which covers February 8–13 in local time. The five rows below are the complete synthetic dataset for that interval. `Glass Harbor` appears twice in the raw credits of row E to exercise normalization. D and E deliberately share a second to test Viewer storage independently of any upstream implementation's uniqueness behavior.

| Row | `played_at` (UTC) | Local date | Title | Raw credits | Album | Listened seconds |
| --- | --- | --- | --- | --- | --- | --- |
| A | `2026-02-10T22:00:00Z` | `2026-02-11` | Paper Satellites | Glass Harbor, North Circuit | Folded Maps | 120 |
| B | `2026-02-11T21:59:59Z` | `2026-02-11` | Quiet Relay | Glass Harbor | null | null |
| C | `2026-02-11T22:00:00Z` | `2026-02-12` | Paper Satellites | North Circuit, Glass Harbor | Folded Maps | 150 |
| D | `2026-02-13T06:15:00Z` | `2026-02-13` | Magnet Kites | North Circuit | null | null |
| E | `2026-02-13T06:15:00Z` | `2026-02-13` | Paper Satellites | North Circuit, Glass Harbor, Glass Harbor | Night Index | 90 |

Use `start_date=2026-02-11&end_date=2026-02-14&timezone=Europe/Helsinki` to verify the examples in the contract.

| Result | Expected |
| --- | --- |
| Overview | 5 `plays`, 3 `unique_tracks`, 2 `unique_artists`, 360 `known_duration_seconds`, 3 `plays_with_duration`, 2 `plays_without_duration`. |
| Artists | Glass Harbor 4, North Circuit 4, in that order. |
| Tracks | Paper Satellites 3, Magnet Kites 1, Quiet Relay 1, in that order. |
| Activity | February 11 has 2 plays, February 12 has 1, and February 13 has 2. All are `scanned`. |
| Search | `q=harbor` returns E, C, B, A in that order. With `limit=1`, the first item is E and the next cursor points past it. |
| Recent | With `limit=2`, D and E in that order. The two local IDs order the tie by descending binary comparison. |
| Comparison | The previous period is February 8–10 and has zero for every total, `play_delta` is 5, and `play_delta_pct` is null. |

With the same date request and `covered_from` moved to `2026-02-11T10:00:00Z`, remove row A from the synthetic cache. February 11 is now `partial` with 1 play. Extending `end_date` to February 15 adds February 14 as `unscanned` with `plays: null`. In a comparison with either change, both deltas are null.

## Frontend display aggregates

The UI uses API overview/rankings/activity/comparison values for period totals.
It reads every cursor page of a fixed explicit range before displaying daily
artist segments, calendar winners or map links. These paginated reads are not a
snapshot; concurrent imports can change the observed history. Unscanned activity
is unavailable, scanned zero is zero, and partial observations stay provisional.

Daily bars partition each observed listen once: rank artists by their full
credited play counts, then assign a collaborative listen to its highest-ranked
credited artist. The first three artists occupy the upper sections, and all
remaining listens form Others at the bottom. Drilldowns retain full artist
credits and song totals; their sum can exceed the bar total.

Calendar album groups use the exact non-null album title and canonical credited
artist array. Rank by plays, then UTF-8 byte order of title and artist array to
break ties. Missing albums do not become invented titles. Map edges exist only
for artist pairs credited on the same imported listen. These are UI display
aggregates, not new API or database fields.
