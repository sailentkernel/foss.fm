import type { components } from "./schema";
export type Listen = components["schemas"]["Listen"];
export type Overview = components["schemas"]["Overview"];
export type Rankings = components["schemas"]["Rankings"];
export type Activity = components["schemas"]["Activity"];
export type Comparison = components["schemas"]["Comparison"];
export type SyncStatus = components["schemas"]["SyncStatus"];
export type History = components["schemas"]["HistoryPage"];
export type Filters = {
  start_date: string;
  end_date: string;
  timezone: string;
};
export async function get<T>(
  path: string,
  query: Record<string, string | number> = {},
  signal?: AbortSignal,
): Promise<T> {
  const response = await fetch(
    "/api/v1/" +
      path +
      "?" +
      new URLSearchParams(
        Object.entries(query).map(([k, v]) => [k, String(v)]),
      ),
    { signal, headers: { Accept: "application/json" }, cache: "no-store" },
  );
  if (!response.headers.get("content-type")?.includes("application/json"))
    throw new Error(
      "The dashboard did not return JSON. Check that the Go backend is running.",
    );
  const body = await response.json();
  if (!response.ok)
    throw new Error(body?.error?.message || "The dashboard request failed.");
  return body as T;
}
export async function allListens(
  filters: Filters,
  signal: AbortSignal,
  progress?: (count: number) => void,
): Promise<Listen[]> {
  const items = new Map<string, Listen>(),
    cursors = new Set<string>();
  let cursor: string | null = null;
  do {
    const page: History = await get<History>(
      "listens",
      { ...filters, limit: 100, ...(cursor ? { cursor } : {}) },
      signal,
    );
    for (const item of page.items) items.set(item.id, item);
    progress?.(items.size);
    cursor = page.next_cursor;
    if (cursor && cursors.has(cursor))
      throw new Error(
        "History pagination repeated a cursor. Retry the request.",
      );
    if (cursor) cursors.add(cursor);
  } while (cursor);
  return [...items.values()];
}
