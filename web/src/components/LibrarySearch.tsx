import { useEffect, useState } from "react";
import { getPlayData } from "../api/client";
import type { LibraryPage } from "../api/client";
import { useArtwork } from "./Artwork";
import { AlbumCollection, ArtistCards, EmptyState, SectionHeading, TrackRanks } from "./Listening";
import type { AlbumLayout } from "./Listening";

export const searchKinds = { artists: "Artists", albums: "Albums", tracks: "Songs" } as const;
export type SearchKind = keyof typeof searchKinds;

export function SearchResults({ kind, query, sort, sourceID, online, revision, compact = false, albumLayout = "library" }: {
  kind: SearchKind; query: string; sort: string; sourceID: string; online: boolean; revision?: number; compact?: boolean;
  albumLayout?: AlbumLayout;
}) {
  const needle = query.trim();
  const key = JSON.stringify([needle, sort, kind, revision]);
  const [state, setState] = useState<{ key: string; result?: LibraryPage; error?: string }>();
  const [request, setRequest] = useState({ key: "", offset: 0, attempt: 0 });
  const offset = request.key === key ? request.offset : 0;
  const [pending, setPending] = useState(false);
  const data = state?.key === key ? state : undefined;

  useEffect(() => {
    if (!needle) return;
    const controller = new AbortController();
    setPending(true);
    setState((previous) => previous?.key === key ? { ...previous, error: undefined } : undefined);
    const timer = setTimeout(() => {
      void getPlayData<LibraryPage>("library/search", { kind, q: needle, sort, limit: compact ? 5 : 24, offset }, controller.signal, revision, request.attempt)
        .then((result) => {
          if (!controller.signal.aborted) setState(previous => ({
            key,
            result: {
              items: offset > 0 && previous?.key === key && previous.result
                ? [...previous.result.items.slice(0, offset), ...result.items] : result.items,
              next_offset: result.next_offset,
            },
          }));
        }).catch((error: Error) => {
          if (!controller.signal.aborted) setState((previous) => ({
            key, result: previous?.key === key ? previous.result : undefined, error: error.message,
          }));
        }).finally(() => {
          if (!controller.signal.aborted) setPending(false);
        });
    }, offset ? 0 : 180);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [key, needle, kind, sort, compact, offset, request.attempt, revision]);

  const items = data?.result?.items ?? [];
  const { batch } = useArtwork(sourceID, online,
    kind === "artists" ? [] : items.flatMap(item => item.listen_id && (kind === "albums" || item.album) ? [item.listen_id] : []),
    kind === "artists" ? items.map(item => item.name) : [], revision);
  const next = data?.result?.next_offset;

  if (!needle) return null;
  return <section className="search-section" aria-label={`Search results for ${searchKinds[kind].toLowerCase()}`}>
    {!compact && <SectionHeading title={searchKinds[kind]} />}
    {data?.error && <p className="notice" role="alert">{data.error}{" "}
      <button className="text-link" onClick={() => setRequest({ key, offset, attempt: request.attempt + 1 })}>Retry</button>
    </p>}
    {!data && <p className="notice" role="status">Searching {searchKinds[kind].toLowerCase()}…</p>}
    {data?.result && (items.length ? <>
      {kind === "artists" && <ArtistCards entries={items} artwork={batch} list={compact} />}
      {kind === "albums" && <AlbumCollection layout={albumLayout} artwork={batch} albums={items.map(item => ({
        key: JSON.stringify(item.release_mbid ? [item.release_mbid] : [item.name, item.artists ?? []]),
        title: item.name, artists: item.artists ?? [], plays: item.plays, listenID: item.listen_id!,
      }))} />}
      {kind === "tracks" && <TrackRanks artwork={batch} entries={items.map(item => ({
        row: { id: item.listen_id!, title: item.name, artists: item.artists ?? [], album: item.album ?? null }, plays: item.plays,
      }))} />}
      {next != null && (compact
        ? <a className="text-link" href={"#search?" + new URLSearchParams({ kind, q: needle })}>See all matching artists</a>
        : <button className="settings-button load-more" disabled={pending} onClick={() => setRequest({ key, offset: next, attempt: 0 })}>
          {pending ? "Loading…" : "Load more " + searchKinds[kind].toLowerCase()}
        </button>)}
    </> : <EmptyState title={"No matching " + searchKinds[kind].toLowerCase()} />)}
  </section>;
}
