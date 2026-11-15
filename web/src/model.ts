import type { Listen } from "./api/client";
export const shift = (key: string, n: number) => {
  const d = new Date(key + "T12:00:00Z");
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
};
export function localDay(instant: string, zone: string) {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: zone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).formatToParts(new Date(instant));
  return ["year", "month", "day"]
    .map((k) => parts.find((p) => p.type === k)!.value)
    .join("-");
}
export const label = (date: string) =>
  new Date(date + "T12:00:00Z").toLocaleDateString("en-GB", {
    timeZone: "UTC",
    day: "numeric",
    month: "short",
  });
export function binary(a: string, b: string) {
  const x = new TextEncoder().encode(a),
    y = new TextEncoder().encode(b);
  for (let i = 0; i < Math.min(x.length, y.length); i++)
    if (x[i] !== y[i]) return x[i] - y[i];
  return x.length - y.length;
}
export type Artist = {
  name: string;
  plays: number;
  songs: { title: string; artists: string[]; plays: number }[];
};
export function artists(rows: Listen[]): Artist[] {
  const names = new Map<
    string,
    Map<string, { title: string; artists: string[]; plays: number }>
  >();
  for (const row of rows)
    for (const name of row.artists) {
      if (!names.has(name)) names.set(name, new Map());
      const songs = names.get(name)!,
        key = JSON.stringify([row.title, row.artists]);
      const song = songs.get(key) || {
        title: row.title,
        artists: row.artists,
        plays: 0,
      };
      song.plays++;
      songs.set(key, song);
    }
  return [...names]
    .map(([name, songs]) => ({
      name,
      plays: [...songs.values()].reduce((n, s) => n + s.plays, 0),
      songs: [...songs.values()].sort(
        (a, b) =>
          b.plays - a.plays ||
          binary(a.title, b.title) ||
          binary(JSON.stringify(a.artists), JSON.stringify(b.artists)),
      ),
    }))
    .sort((a, b) => b.plays - a.plays || binary(a.name, b.name));
}
export function segments(rows: Listen[]) {
  const top = artists(rows).slice(0, 3),
    rank = new Map(top.map((a, i) => [a.name, i])),
    counts = [0, 0, 0, 0];
  for (const row of rows) {
    let index = 3;
    for (const name of row.artists)
      index = Math.min(index, rank.get(name) ?? 3);
    counts[index]++;
  }
  return [
    ...top.map((a, i) => ({ name: a.name, count: counts[i], rank: i + 1 })),
    { name: "Others", count: counts[3], rank: 4 },
  ].filter((s) => s.count > 0);
}
export function topAlbum(rows: Listen[]) {
  const albums = new Map<
    string,
    { title: string; artists: string[]; plays: number }
  >();
  for (const row of rows) {
    if (row.album === null) continue;
    const key = JSON.stringify([row.album, row.artists]),
      a = albums.get(key) || {
        title: row.album,
        artists: row.artists,
        plays: 0,
      };
    a.plays++;
    albums.set(key, a);
  }
  return (
    [...albums.values()].sort(
      (a, b) =>
        b.plays - a.plays ||
        binary(a.title, b.title) ||
        binary(JSON.stringify(a.artists), JSON.stringify(b.artists)),
    )[0] ?? null
  );
}
export function duration(rows: Listen[]) {
  let seconds = 0,
    known = 0;
  for (const row of rows)
    if (row.duration_seconds !== null) {
      known++;
      seconds += row.duration_seconds;
    }
  return { seconds, known, missing: rows.length - known };
}
export function connections(rows: Listen[]) {
  const pairs = new Map<string, { a: string; b: string; plays: number }>();
  for (const row of rows)
    for (let i = 0; i < row.artists.length; i++)
      for (let j = i + 1; j < row.artists.length; j++) {
        const [a, b] = [row.artists[i], row.artists[j]],
          key = JSON.stringify([a, b]),
          pair = pairs.get(key) || { a, b, plays: 0 };
        pair.plays++;
        pairs.set(key, pair);
      }
  return [...pairs.values()];
}

export function recordedTime(seconds: number, unit: string) {
  const value = seconds / (unit === "hours" ? 3600 : 60);
  const precision = unit === "hours" ? 2 : 1;
  if (value > 0 && value < 10 ** -precision)
    return "<" + (10 ** -precision).toFixed(precision);
  return value.toLocaleString(undefined, { maximumFractionDigits: precision });
}
