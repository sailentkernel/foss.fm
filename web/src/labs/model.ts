import type { Activity, Listen } from "../api/client";
import { albumKey, binary, duration, shift } from "../model";
import { albumLink, artistLink } from "../components/Listening";
import type { BubbleMeasure, WallPreferences } from "./preferences";

export type Album = { key: string; title: string; credits: string[]; rows: Listen[]; reference: string };
export function albums(rows: Listen[]): Album[] {
  const grouped = new Map<string, Album>();
  for (const row of rows) {
    if (row.album === null) continue;
    const key = albumKey(row);
    const album = grouped.get(key) ?? { key, title: row.album, credits: row.album_artists ?? row.artists, rows: [], reference: row.id };
    album.rows.push(row);
    grouped.set(key, album);
  }
  return [...grouped.values()].sort((a, b) => b.rows.length - a.rows.length || binary(a.key, b.key));
}
export const artistURL = artistLink;
export const albumURL = (album: Album) => albumLink(album.key, album.title);
export const palette = ["#6f8777", "#8c7e9b", "#ae8856", "#72929d", "#a07e74", "#7f8581"];

export type LabArtist = { name: string; items: Listen[]; plays: number; seconds: number; recent: number };

export function labArtistTotals(rows: Listen[]): LabArtist[] {
  const byArtist = new Map<string, { items: Listen[]; recent: number }>();
  for (const row of rows) {
    const playedAt = Date.parse(row.played_at);
    for (const name of row.artists) {
      const artist = byArtist.get(name) ?? { items: [], recent: playedAt };
      artist.items.push(row);
      artist.recent = Math.max(artist.recent, playedAt);
      byArtist.set(name, artist);
    }
  }
  return [...byArtist].map(([name, { items, recent }]) => ({ name, items, plays: items.length, seconds: duration(items).seconds, recent }));
}

export function rankLabArtists(totals: LabArtist[], sort: WallPreferences["sort"]) {
  return [...totals].sort((a, b) => b[sort] - a[sort] || binary(a.name, b.name));
}

export function bubbleRanking(totals: LabArtist[], measure: BubbleMeasure) {
  const ranked = rankLabArtists(totals.filter(entry => entry[measure] > 0), measure);
  return { list: ranked.slice(0, 12), count: ranked.length, total: totals.reduce((sum, entry) => sum + entry[measure], 0),
    colors: new Map(totals.map(({ name }, i) => [name, palette[i % palette.length]])) };
}

export function datesBetween(start: string, end: string) {
  const days: string[] = [];
  for (let date = start; date < end && days.length < 366; date = shift(date, 1)) days.push(date);
  return days;
}
export function monthsBefore(end: string, months: number) {
  const date = new Date(end.slice(0, 7) + "-01T12:00:00Z");
  date.setUTCMonth(date.getUTCMonth() - months);
  const lastDay = new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 1, 0)).getUTCDate();
  date.setUTCDate(Math.min(Number(end.slice(-2)), lastDay));
  return date.toISOString().slice(0, 10);
}
export function observedStreak(days: Activity["days"]) {
  let run = 0, longest = 0;
  for (const day of days) {
    run = day.plays ? run + 1 : 0;
    longest = Math.max(longest, run);
  }
  let index = days.length - 1, current = 0;
  if (days[index]?.scan_status === "partial" && days[index]?.plays === 0) index--;
  while (index >= 0 && days[index--].plays) current++;
  return { current, longest };
}
export type LabColors = { bg: string; ink: string; accent: string };
export const colors = (value: LabColors) => value;
export function mix(a: string, b: string, weight: number) {
  return "#" + [1, 3, 5].map(i => Math.round(parseInt(a.slice(i, i + 2), 16) * weight + parseInt(b.slice(i, i + 2), 16) * (1 - weight)).toString(16).padStart(2, "0")).join("");
}
export function contrast(a: string, b: string) {
  const light = (hex: string) => {
    const c = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255).map(n => n <= .04045 ? n / 12.92 : ((n + .055) / 1.055) ** 2.4);
    return .2126 * c[0] + .7152 * c[1] + .0722 * c[2];
  };
  const x = light(a), y = light(b);
  return (Math.max(x, y) + .05) / (Math.min(x, y) + .05);
}
