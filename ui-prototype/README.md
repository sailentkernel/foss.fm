# Maloja — Your listening, in focus

A combined front-end prototype built from the selected interface studies. Ten light and dark palettes, real local album artwork, and separate sections keep the experience focused.

## Sections

- **Overview** starts with scrobbles, listening time, artists and genres. Select this week, this month, this year, or a custom date range. Click the listening-time card to switch hours/minutes. The selected unit is saved locally.
- **Daily chart** splits every day into its three most-played artists, with Others at the bottom of the stack. Click any segment to open that day's artists. Others contains all remaining artists; expand an artist to see its songs and play counts. Month, year and custom ranges have week navigation. Totals above the chart cover the complete selected timeframe.
- **Listening feed** stays at the bottom of Overview. Search tracks, artists, albums or genres; load more listens; love tracks.
- **Atlas** retains the “Everything is connected” artist map. Artist sizes/counts follow the selected timeframe. Select an artist, highlight a genre, follow a connection, or zoom and scroll the map. Connections remain illustrative.
- **Calendar** shows each day's actual most-played album in the demo history, with large sleeves filling the day cells and a larger selected-album image. Select a day for its album and artists, then open the complete artist/song breakdown. Browse January–November 2026. Dates after the snapshot have no listening.
- **Settings** contains only theme choices, with visual previews: Signal, Graphite, Obsidian, Forest, Dusk, Daylight, Sand, Sage, Lavender and Rose. The five dark and five light palettes are saved in this browser. Previous Light/Dark selections remain supported.

## Run locally

No package installation or build step is required.

```sh
python3 -m http.server 8000 --directory dist
```

Open http://localhost:8000. Section links: `#overview`, `#atlas`, `#calendar`, `#settings`. The previous `#almanac` link opens Calendar.

## Checks

```sh
node --check dist/app.js
node --check dist/model.js
node --check dist/themes.js
node checks/model.test.cjs
```

The model checks reconcile daily artist and song counts, artist/genre/time totals, chart segments, feed entries, calendar rankings, chronological event order, unique event IDs and week navigation across each range.

Browser QA exercised timeframe switching, custom-date validation, hours/minutes, day/artist/song breakdowns, chart navigation, feed search/loading/favorites, map filters/selection/zoom, calendar navigation and daily album details, theme-only settings, local preference persistence, keyboard focus and dialog dismissal. All ten palettes were checked for selection/persistence and chart order. Calendar image fit and responsive pages were checked from 320 to 1440 CSS pixels. Theme text, accent and chart-label color pairs passed 80 contrast checks. Earlier checks also covered long annual minute totals.

## Data and integration boundary

This is a front-end prototype with a deterministic fictional history from 1 January to 14 November 2026. The catalogue contains 14 artists/albums and 24 named tracks. All displayed counts and calendar winners come from the same history; the reference week has 687 scrobbles and the reference month has 1,462. Durations are illustrative fixture values.

There is no connected Maloja, Last.fm or Spotify account, authentication, real scrobbling, or audio playback. Favorites and appearance preferences are browser-local. The actual `maloja-viewer` GitHub checkout/backend was not available in this workspace, so no API integration is claimed.

## Files

- `dist/data.js`: fictional catalogue and local artwork IDs
- `dist/model.js`: deterministic daily history, analytics, week windows, and feed events
- `dist/app.js`: routing, sections, dialogs, search and local preferences
- `dist/themes.js`: palette catalogue and shared first-paint/theme application
- `dist/style.css`: theme previews, section layouts, responsive behavior
- `checks/model.test.cjs`: executable data-consistency checks
- `dist/assets/`: album art, source metadata, self-hosted fonts and their licenses

Original art/font attribution remains in `CREDITS.md` and `dist/assets/credits.json`. Artwork belongs to its respective rights holders. The earlier demo gallery remains available in the previous saved Site version and the previous downloadable demo bundle.
