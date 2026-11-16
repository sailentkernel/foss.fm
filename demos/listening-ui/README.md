# Listening UI design demo

A separate, interactive Maloja Viewer design prototype with **fictional listening history**. It runs locally without a build, credentials or requests to a Maloja server. The production React frontend and Go importer are unchanged.

## Run

From the repository root, with Python 3 installed:

```sh
bash demos/listening-ui/start-demo.sh
```

Open [localhost:5174](http://127.0.0.1:5174/). Pass a different port if needed, for example `bash demos/listening-ui/start-demo.sh 5175`. The server binds to loopback; Ctrl+C stops it. No package installation is needed.

## Features

- Overview has an album shelf, three interactive totals, daily artist stacks and an inline library search. Plays opens history; Artists opens the artist list. Both keep the selected date range. Listening time switches between hours/minutes and total minutes, including on profiles and day details.
- Album covers and artist names open full profiles. Profile history links retain their album or artist filter. Search covers the full sample library, supports result categories and preserves queries in the URL. Press `/` or Ctrl/Cmd+K to focus it.
- Daily bars contain the selected range's top four artists plus Other. Artist segments open profiles. Other opens a breakdown with the exact day/range and excluded artists preserved in its URL. Empty segments are omitted.
- Preferences provides sidebar/top navigation, a custom navigation color, System/Light/Dark modes, theme presets, fonts and custom page colors. Navigation text adjusts for contrast. Layout, color, appearance and time units persist in local browser storage.
- The sync interval preference defaults to 10 minutes and accepts 1–1,440 whole minutes. **It saves a demo preference only; this prototype does not run imports or change the real backend interval.**
- Labs includes activity history, an album quilt editor with PNG download, artist velocity, listening grid, artist bubbles and artist wall. All visualizations derive from the sample events.
- Activity history shows tracked plays, the busiest weekday and current/longest streaks above a purple daily heatmap. Choose the last 3, 6 or 12 months ending on the sample's final date, 16 November 2026. Streaks are bounded by that range; an unfinished final day retains yesterday's streak. Select a day for details using the squares, arrow keys or the date picker. The view follows appearance preferences.
- History includes search and pagination; the calendar opens daily listening details. Controls use native links, buttons and visible keyboard focus.

## Design review

The original overview gave setup details, timezone controls, sync status and unavailable statistics too much prominence before showing music. Small labels and repeated borders weakened the hierarchy.

This prototype leads with recognizable album artwork, uses ordinary system typography, neutral page colors, a compact application shell and boxed totals. Source details sit in a disclosure. Search stays beside the listening list; experiments stay in Labs. Copy describes actions and data directly.

## Scope and assets

There are 552 deterministic sample plays from 1–16 November 2026, five fictional artists and six fictional albums. No live importing, production artwork management or collaboration map is implemented here. The existing application retains those responsibilities.

The default font uses the operating system's sans-serif stack. Optional bundled DM Sans files are covered by `assets/dmsans-OFL.txt`. Album illustrations are original SVGs embedded in `app.js`. The prototype uses standalone HTML/CSS/JavaScript as a design artifact; the production frontend remains React and TypeScript.

## Validation

Run `node --test demos/listening-ui/tests/activity.test.cjs` from the repository root for activity totals, streaks, empty history, rolling month ranges, leap days and calendar alignment.

Browser checks cover main routes, inline search, profile links, selected-period totals, artist/Other drilldowns, preferences, reload persistence, time conversion by mouse/Enter/Space, and both navigation layouts at phone widths. Navigation contrast was checked against light, dark, gray and saturated colors. Quilt export produces a real PNG. The browser console has no errors or warnings in the tested flows.

Artist-chart segments retain proportional heights; some are consequently small pointer targets. The collapsible **Daily breakdown** exposes the same destinations as larger links for keyboard and touch access.
