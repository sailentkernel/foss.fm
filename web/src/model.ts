import type { Activity, Listen } from "./api/client";
export const shift = (key: string, n: number) => {
  const d = new Date(key + "T12:00:00Z");
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
};
export function localDay(instant: string, zone: string) {
  const parts = dateFormat(instant, zone, {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }, "en-CA");
  return ["year", "month", "day"]
    .map((k) => parts.find((p) => p.type === k)!.value.padStart(k === "year" ? 4 : 2, "0"))
    .join("-");
}

export function validZone(zone: string) {
  if (/^[+-](0\d|1\d|2[0-3]):[0-5]\d$/.test(zone)) return true;
  if (!zone || zone === "Local" || /^[+-]/.test(zone)) return false;
  try {
    new Intl.DateTimeFormat("en", { timeZone: zone });
    return true;
  } catch {
    return false;
  }
}

function dateFormat(
  instant: string, zone: string, options: Intl.DateTimeFormatOptions, locale?: string,
) {
  const date = new Date(instant);
  if (/^[+-]\d\d:\d\d$/.test(zone)) {
    const minutes = Number(zone.slice(1, 3)) * 60 + Number(zone.slice(4));
    date.setTime(date.getTime() + (zone[0] === "-" ? -minutes : minutes) * 60000);
    zone = "UTC";
  }
  return new Intl.DateTimeFormat(locale, { ...options, timeZone: zone }).formatToParts(date);
}

export function localTimestamp(instant: string, zone: string) {
  return dateFormat(instant, zone, { dateStyle: "medium", timeStyle: "short" }, "en-GB")
    .map((part) => part.value).join("");
}
export const calendarLabel = (date: string, options: Intl.DateTimeFormatOptions) =>
  new Date(date + "T12:00:00Z").toLocaleDateString("en-GB", { ...options, timeZone: "UTC" });
export const label = (date: string, withYear = false) =>
  calendarLabel(date, {
    day: "numeric",
    month: "short",
    year: withYear ? "numeric" : undefined,
  });
export const playCount = (plays: number) => plays.toLocaleString() + (Math.abs(plays) === 1 ? " play" : " plays");

export const coverageLabels = {
  unscanned: "Unscanned",
  partial: "Partially scanned",
  scanned: "Scanned",
} satisfies Record<Activity["days"][number]["scan_status"], string>;

const artistColors = [
  "#6f8777", "#8c7e9b", "#ae8856", "#72929d", "#a07e74", "#837a5e",
  "#a86e86", "#65899c", "#8d8658", "#668a8a", "#9d7567", "#7286b4",
];

export function artistColor(name: string) {
  let hash = 2166136261;
  for (const character of name) hash = Math.imul(hash ^ character.codePointAt(0)!, 16777619);
  return artistColors[(hash >>> 0) % artistColors.length];
}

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
export function segments(rows: Listen[], top = artists(rows).slice(0, 3).map((artist) => artist.name)) {
  const rank = new Map(top.map((name, i) => [name, i]));
  const counts = Array<number>(top.length + 1).fill(0);
  for (const row of rows) {
    let index = top.length;
    for (const name of row.artists)
      index = Math.min(index, rank.get(name) ?? top.length);
    counts[index]++;
  }
  return [
    ...top.map((name, i) => ({ name, count: counts[i], rank: i + 1 })),
    { name: "Others", count: counts[top.length], rank: top.length + 1 },
  ].filter((s) => s.count > 0);
}
export function albumKey(row: Listen) {
  return row.album === null ? "" : JSON.stringify(row.release_mbid
    ? [row.release_mbid] : [row.album, row.album_artists ?? row.artists]);
}

export type Album = { key: string; title: string; artists: string[]; plays: number; listenID: string };

export function albums(rows: Listen[]) {
  const result = new Map<string, Album>();
  for (const row of rows) {
    if (row.album === null) continue;
    const key = albumKey(row);
    const album = result.get(key);
    if (album) album.plays++;
    else result.set(key, { key, title: row.album, artists: row.album_artists ?? row.artists, listenID: row.id, plays: 1 });
  }
  return [...result.values()];
}

export function topAlbum(rows: Listen[]) {
  return albums(rows).sort((a, b) => b.plays - a.plays || binary(a.title, b.title) ||
    binary(JSON.stringify(a.artists), JSON.stringify(b.artists)) || binary(a.key, b.key))[0] ?? null;
}

export function topAlbumsByArtist(rows: Listen[]) {
  const byArtist = new Map<string, Listen[]>();
  for (const row of rows) {
    if (row.album === null) continue;
    for (const artist of row.artists) {
      const plays = byArtist.get(artist);
      if (plays) plays.push(row);
      else byArtist.set(artist, [row]);
    }
  }
  return new Map([...byArtist].map(([artist, plays]) => [artist, topAlbum(plays)]));
}

export function rankedTracks(rows: Listen[]) {
  const result = new Map<string, { row: Listen; plays: number }>();
  for (const row of rows) {
    const key = JSON.stringify([row.title, row.artists, albumKey(row)]);
    const track = result.get(key);
    if (track) track.plays++;
    else result.set(key, { row, plays: 1 });
  }
  return [...result.values()].sort((a, b) => b.plays - a.plays || binary(a.row.title, b.row.title));
}

export function listeningTime(seconds: number, unit: string) {
  if (seconds > 0 && seconds < 60) return "<1 min";
  if (unit === "minutes" || seconds < 3600) return recordedTime(seconds, "minutes") + " min";
  const minutes = Math.round(seconds / 60);
  return `${Math.floor(minutes / 60).toLocaleString()} h ${minutes % 60} min`;
}

export function duration(rows: Listen[]) {
  let seconds = 0,
    known = 0;
  for (const row of rows)
    if (row.duration_seconds !== null) {
      known++;
      seconds += row.duration_seconds;
    }
  const estimated = rows.filter((row) => row.duration_seconds === null && row.track_length_seconds);
  for (const row of estimated) seconds += row.track_length_seconds!;
  return { seconds, known, estimated: estimated.length, missing: rows.length - known - estimated.length };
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
