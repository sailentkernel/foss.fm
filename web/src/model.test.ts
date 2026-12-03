import { describe, it, expect, vi, afterEach } from "vitest";
import { readFileSync } from "node:fs";
import {
  artists,
  dailyTopArtists,
  segments,
  topAlbum,
  duration,
  localDay,
  connections,
  shift,
  recordedTime,
} from "./model";
import { allListens, get } from "./api/client";
import type { Listen } from "./api/client";
const raw = JSON.parse(
  readFileSync(
    new URL("../../testdata/demo/listens.json", import.meta.url),
    "utf8",
  ),
) as Omit<Listen, "id">[];
const rows = raw.map((r, i) => ({
  ...r,
  id: String(i).padStart(64, "0") + ".1",
}));
function collection(items: Listen[], next_cursor: string | null) {
  return {
    tracks: items.map(row => [row.title, row.artists, row.album, row.album_artists ?? [], row.release_mbid ?? ""]),
    plays: items.map((row, i) => [row.id, Date.parse(row.played_at) / 1000, i, row.duration_seconds, row.track_length_seconds ?? null]),
    next_cursor,
  };
}
afterEach(() => vi.unstubAllGlobals());
describe("documented shared listening fixture", () => {
  it("keeps full collaboration credits but partitions bars without double counting", () => {
    expect(artists(rows).map((a) => [a.name, a.plays])).toEqual([
      ["Glass Harbor", 4],
      ["North Circuit", 4],
    ]);
    expect(segments(rows).reduce((n, s) => n + s.count, 0)).toBe(5);
    expect(segments(rows).find((s) => s.name === "Glass Harbor")?.count).toBe(
      4,
    );
  });
  it("uses recorded duration only, and real album metadata", () => {
    expect(duration(rows)).toEqual({ seconds: 360, known: 3, estimated: 0, missing: 2 });
    expect(topAlbum(rows)?.title).toBe("Folded Maps");
    expect(topAlbum(rows.filter((r) => r.album === null))).toBeNull();
    expect(
      duration(rows.filter((r) => r.duration_seconds === null)).known,
    ).toBe(0);
  });
  it("buckets UTC instants in the selected timezone including a DST edge", () => {
    expect(rows.map((r) => localDay(r.played_at, "Europe/Helsinki"))).toEqual([
      "2026-02-11",
      "2026-02-11",
      "2026-02-12",
      "2026-02-13",
      "2026-02-13",
    ]);
    expect(localDay("2026-03-29T00:59:59Z", "Europe/Helsinki")).toBe(
      "2026-03-29",
    );
    expect(shift("2026-03-29", 1)).toBe("2026-03-30");
  });
  it("derives map edges only from imported collaboration credits", () => {
    expect(connections(rows)).toEqual([
      { a: "Glass Harbor", b: "North Circuit", plays: 3 },
    ]);
    expect(connections(rows.filter((r) => r.artists.length === 1))).toEqual([]);
  });
});
describe("real API client", () => {
  it("reads every cursor page using identical explicit dates and relative URLs", async () => {
    const f = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify(collection(rows.slice(0, 2), "next")),
          { headers: { "content-type": "application/json" } },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify(collection(rows.slice(2), null)),
          { headers: { "content-type": "application/json" } },
        ),
      );
    vi.stubGlobal("fetch", f);
    const filters = {
      start_date: "2026-02-11",
      end_date: "2026-02-14",
      timezone: "Europe/Helsinki",
    };
    expect(
      await allListens(filters, new AbortController().signal),
    ).toHaveLength(5);
    expect(String(f.mock.calls[1][0])).toContain("cursor=next");
    expect(String(f.mock.calls[1][0])).toContain("start_date=2026-02-11");
    expect(String(f.mock.calls[0][0])).toMatch(/^\/api\/v1\/listens\/collection\?/);
  });
  it("rejects repeated cursors instead of hanging or pretending history is complete", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(JSON.stringify(collection([], "repeat")), {
            headers: { "content-type": "application/json" },
          }),
      ),
    );
    await expect(
      allListens(
        { start_date: "2026-02-11", end_date: "2026-02-14", timezone: "UTC" },
        new AbortController().signal,
      ),
    ).rejects.toThrow("repeated a cursor");
  });
  it("shows API failure without substituting demo data and rejects HTML fallback", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response(
            JSON.stringify({
              error: { message: "The local history store is unavailable." },
            }),
            { status: 503, headers: { "content-type": "application/json" } },
          ),
      ),
    );
    await expect(get("stats/overview")).rejects.toThrow("local history");
    vi.stubGlobal(
      "fetch",
      vi.fn(
        async () =>
          new Response("<html>SPA</html>", {
            headers: { "content-type": "text/html" },
          }),
      ),
    );
    await expect(get("stats/overview")).rejects.toThrow("did not return JSON");
  });
});

it("keeps positive short durations visible and reserves zero for recorded zero", () => {
  expect(recordedTime(120, "hours")).toBe("0.03");
  expect(recordedTime(1, "hours")).toBe("<0.01");
  expect(recordedTime(0, "minutes")).toBe("0");
  expect(recordedTime(360, "minutes")).toBe("6");
});
it("puts genuine remaining artists in Others while preserving collaboration totals", () => {
  const extended = [
    ...rows,
    { ...rows[0], id: "extra.1", artists: ["Silver Orchard"] },
    { ...rows[0], id: "extra.2", artists: ["Amber Current"] },
  ];
  const bars = segments(extended);
  expect(bars.at(-1)?.name).toBe("Others");
  expect(bars.at(-1)?.count).toBe(1);
  expect(bars.reduce((n, s) => n + s.count, 0)).toBe(7);
});


it("chooses three artists separately for each day and groups that day’s remaining plays", () => {
  const listens = (names: string[]) => names.map((name, i) => ({ ...rows[0], id: String(i), artists: [name] }));
  const first = listens(["A", "A", "A", "B", "B", "C", "D"]);
  const second = listens(["D", "D", "E", "E", "F", "A"]);
  expect(dailyTopArtists(first)).toEqual(["A", "B", "C"]);
  expect(dailyTopArtists(second)).toEqual(["D", "E", "A"]);
  expect(segments(first).at(-1)).toMatchObject({ name: "Others", count: 1 });
  expect(segments(second).at(-1)).toMatchObject({ name: "Others", count: 1 });
});
