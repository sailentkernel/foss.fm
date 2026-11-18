import { expect, it } from "vitest";
import type { Activity } from "../api/client";
import { albumKey } from "../model";
import { albums, albumURL, monthsBefore, observedStreak } from "./model";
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
