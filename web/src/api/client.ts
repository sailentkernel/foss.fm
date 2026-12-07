import type { components, paths } from "./schema";
export type Profile = components["schemas"]["Profile"];
export type ProfileVisibility = components["schemas"]["ProfileVisibility"];
export type PublicProfile = components["schemas"]["PublicProfile"];
export type ProfilePage = components["schemas"]["ProfilePage"];
export type ConnectionKind = components["schemas"]["ConnectionKind"];

let activeAccount: string | undefined;

export function setSessionAccount(account?: string) {
  activeAccount = account;
}

function requestHeaders(account?: string) {
  const headers = new Headers({ Accept: "application/json" });
  if (account) headers.set("X-Viewer-Account", account);
  return headers;
}

function checkSession(response: Response, account?: string) {
  if (response.status === 401 && account && account === activeAccount) {
    window.dispatchEvent(new CustomEvent("viewer-session-ended", { detail: account }));
  }
}

export class APIError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
  }
}

export type AlbumSummary = components["schemas"]["AlbumSummary"];
export type CatalogAlbums = components["schemas"]["CatalogAlbums"];
export type CatalogArtists = components["schemas"]["CatalogArtists"];
export type LibraryPage = components["schemas"]["LibraryPage"];
export type Velocity = components["schemas"]["Velocity"];
export type Listen = components["schemas"]["Listen"];
export type ListenCorrection = components["schemas"]["ListenCorrection"];
export type Overview = components["schemas"]["Overview"];
export type Rankings = components["schemas"]["Rankings"];
export type Activity = components["schemas"]["Activity"];
export type Comparison = components["schemas"]["Comparison"];
export type HistoryStatus = components["schemas"]["HistoryStatus"];
export type ListenBrainzToken = components["schemas"]["ListenBrainzTokenResponse"];
export type ListenBrainzKey = components["schemas"]["ListenBrainzKey"];
export type History = components["schemas"]["HistoryPage"];
export type Settings = components["schemas"]["Settings"];
export type HistoryImport = components["schemas"]["HistoryImport"];
export type SettingsInput = components["schemas"]["SettingsInput"];
export type ArtworkBatch = components["schemas"]["ArtworkBatch"];
export type ArtworkItem = components["schemas"]["ArtworkItem"];
export type ArtworkOverride = components["schemas"]["ArtworkOverride"];
export type Filters = {
  start_date: string;
  end_date: string;
  timezone: string;
};
export async function get<T>(
  path: string,
  query: Record<string, string | number> = {},
  signal?: AbortSignal,
  bindAccount = true,
): Promise<T> {
  const account = bindAccount ? activeAccount : undefined;
  const response = await fetch(
    "/api/v1/" +
      path +
      "?" +
      new URLSearchParams(
        Object.entries(query).map(([k, v]) => [k, String(v)]),
      ),
    { signal, headers: requestHeaders(account), cache: "no-store", credentials: "same-origin" },
  );
  checkSession(response, account);
  return json<T>(response);
}

export async function send<T>(
  path: string,
  method: "POST" | "PUT" | "DELETE",
  body: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const account = path === "auth/login" || path === "auth/register" ? undefined : activeAccount;
  const headers = requestHeaders(account);
  if (body !== undefined) headers.set("Content-Type", "application/json");
  const response = await fetch("/api/v1/" + path, {
    method,
    signal,
    headers,
    credentials: "same-origin",
    body: JSON.stringify(body),
  });
  checkSession(response, account);
  return json<T>(response);
}

export async function avatarImage(signal: AbortSignal) {
  const account = activeAccount;
  const headers = requestHeaders(account);
  headers.set("Accept", "image/png, image/jpeg");
  const response = await fetch("/api/v1/auth/avatar", { signal, headers, cache: "no-store", credentials: "same-origin" });
  checkSession(response, account);
  if (!response.ok) await json(response);
  return response.blob();
}

export async function importHistory(file: File, format: paths["/api/v1/history/import"]["post"]["parameters"]["query"]["format"], account: string, signal: AbortSignal) {
  const headers = requestHeaders(account);
  headers.set("Content-Type", "application/octet-stream");
  const query = new URLSearchParams({ format });
  const response = await fetch("/api/v1/history/import?" + query, {
    method: "POST", headers, credentials: "same-origin", body: file, signal,
  });
  checkSession(response, account);
  return json<HistoryImport>(response);
}

export type HistoryExportFormat = paths["/api/v1/history/export"]["get"]["parameters"]["query"]["format"];

export async function exportHistory(format: HistoryExportFormat, filters: Record<string, string>, signal: AbortSignal) {
  const account = activeAccount;
  const headers = requestHeaders(account);
  const type = format === "csv" ? "text/csv" : "application/json";
  headers.set("Accept", type);
  const query = new URLSearchParams({ ...filters, format });
  const response = await fetch("/api/v1/history/export?" + query, {
    headers, signal, cache: "no-store", credentials: "same-origin",
  });
  checkSession(response, account);
  if (!response.ok) await json(response);
  if (!response.headers.get("content-type")?.includes(type)) throw new Error("The dashboard did not return a history file.");
  return response.blob();
}

async function json<T>(response: Response): Promise<T> {
  if (response.status === 204) return undefined as T;
  if (!response.headers.get("content-type")?.includes("application/json"))
    throw new Error(
      "The dashboard did not return JSON. Check that the Go backend is running.",
    );
  const body = await response.json();
  if (!response.ok)
    throw new APIError(body?.error?.message || "The dashboard request failed.", response.status);
  return body as T;
}
export type MusicProfile = components["schemas"]["MusicProfile"];

type CollectionPage = {
  tracks: [title: string, artists: string[], album: string | null, albumArtists: string[], releaseMBID: string, artworkReference?: string][];
  plays: [id: string | null, epoch: number, track: number, duration: number | null, length: number | null][];
  next_cursor: string | null;
};

export async function allListens(
  filters: Record<string, string>,
  signal: AbortSignal,
  progress?: (count: number) => void,
): Promise<Listen[]> {
  const items: Listen[] = [];
  const cursors = new Set<string>();
  let cursor: string | null = null;
  do {
    const page: CollectionPage = await get<CollectionPage>(
      "listens/collection",
      { ...filters, ...(cursor ? { cursor } : {}) },
      signal,
    );
    for (const [id, epoch, track, duration, length] of page.plays) {
      const [title, artists, album, albumArtists, releaseMBID, artworkReference] = page.tracks[track];
      items.push({
        id: id ?? artworkReference!, played_at: new Date(epoch * 1000).toISOString(), title, artists, album, duration_seconds: duration,
        album_artists: albumArtists.length ? albumArtists : undefined, release_mbid: releaseMBID || undefined,
        track_length_seconds: length ?? undefined,
      });
    }
    progress?.(items.length);
    cursor = page.next_cursor;
    if (cursor && cursors.has(cursor)) throw new Error("History pagination repeated a cursor. Retry the request.");
    if (cursor) cursors.add(cursor);
  } while (cursor);
  return items;
}
