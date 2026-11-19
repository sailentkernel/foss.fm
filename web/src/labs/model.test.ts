import { expect, it } from "vitest";
import type { Activity } from "../api/client";
import { albumKey } from "../model";
import { albums, albumURL, monthsBefore, observedStreak } from "./model";
import { genreGraph, packBubbles } from "./artist-graph";
import type { Listen } from "../api/client";

const day = (date: string, plays: number | null, scan_status: "scanned" | "partial" | "unscanned" = "scanned") =>
  ({ date, plays, scan_status } as Activity["days"][number]);

it("ends an observed streak on a scanned zero or unknown day, while leaving an unfinished day open", () => {
  const played = [day("2026-11-16", 4), day("2026-11-17", 2)];
  expect(observedStreak([...played, day("2026-11-18", 0)])).toEqual({ current: 0, longest: 2 });
  expect(observedStreak([...played, day("2026-11-18", null, "unscanned")])).toEqual({ current: 0, longest: 2 });
  expect(observedStreak([...played, day("2026-11-18", 0, "partial")])).toEqual({ current: 2, longest: 2 });
});

it("keeps month ranges within the API limit across leap days and short months", () => {
  expect(monthsBefore("2024-03-31", 1)).toBe("2024-02-29");
  expect(monthsBefore("2025-03-31", 1)).toBe("2025-02-28");
  expect(monthsBefore("2024-02-29", 12)).toBe("2023-02-28");
  expect(monthsBefore("2026-11-19", 12)).toBe("2025-11-19");
});

it("links recovered Labs album identities to the current album profile routes", () => {
  const row = { id: "fixture", album: "Folded Maps", album_artists: ["Glass Harbor"], artists: ["Glass Harbor", "North Circuit"],
    release_mbid: "fixture-release", title: "Paper Satellites", played_at: "2026-11-17T12:00:00Z" } as Listen;
  const record = albums([row, { ...row, id: "fixture-2" }])[0];
  expect(record.rows).toHaveLength(2);
  const query = new URLSearchParams(albumURL(record).split("?")[1]);
  expect(query.get("key")).toBe(albumKey(row));
  expect(query.get("title")).toBe("Folded Maps");
});

it("clusters artists by primary genre and connects shared secondary tags", () => {
  const names = ["Glass Harbor", "North Circuit", "Amber Current", "Studio Guest"];
  const graph = genreGraph(names.map(name => ({ name, plays: 4 })), new Map([
    [names[0], ["indie rock", "dream pop"]], [names[1], ["indie rock"]], [names[2], ["shoegaze", "dream pop"]],
  ]));
  expect(graph.hubs.find(hub => hub.genre === "indie rock")?.nodes.map(node => node.name)).toEqual(names.slice(0, 2));
  expect(graph.links).toEqual([{ a: "indie rock", b: "shoegaze", shared: ["dream pop"] }]);
  expect(graph.hubs.find(hub => hub.genre === "")?.nodes[0].name).toBe(names[3]);
});

it("packs bubbles without overlap and scales their area with the measure above the minimum size", () => {
  const { placed } = packBubbles([100, 25, 10, 5, 3, 2, 1]);
  expect(placed[0].radius).toBe(2 * placed[1].radius);
  for (const [index, point] of placed.entries()) {
    for (const other of placed.slice(index + 1)) {
      expect(Math.hypot(point.x - other.x, point.y - other.y)).toBeGreaterThan(point.radius + other.radius);
    }
  }
});
