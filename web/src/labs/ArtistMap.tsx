import { useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, FormEvent, ReactNode } from "react";
import { send } from "../api/client";
import type { ArtistMapData, ArtistTracks, Filters } from "../api/client";
import { fmt } from "../components/Listening";
import { keep, stored } from "../components/Preferences";
import { playCount } from "../model";
import { useCatalog } from "../pages/useCatalog";
import { genreGraph, webPath } from "./artist-graph";
import type { ArtistNode } from "./artist-graph";
import { mapCounts } from "./preferences";
import type { MapPreferences } from "./preferences";

function normalizeGenres(tags: unknown[]) {
  return [...new Set(tags.flatMap(tag => {
    if (typeof tag !== "string") return [];
    const name = tag.trim().toLowerCase();
    return name && name.length <= 100 ? [name] : [];
  }))].slice(0, 5);
}

function readGenres(key: string): Map<string, string[]> {
  try {
    const entries: unknown = JSON.parse(stored(key, "[]"));
    if (!Array.isArray(entries)) return new Map();
    return new Map(entries.flatMap(entry => Array.isArray(entry) && typeof entry[0] === "string" && Array.isArray(entry[1])
      ? [[entry[0], normalizeGenres(entry[1])] as const] : []));
  } catch {
    return new Map();
  }
}

const genreName = (genre: string) => genre || "Unclassified";

export function ArtistMap({ edges, nodes, active, onSelect, children, range, revision, sourceID, storageKey, preferences, onMapChange }: {
  edges: ArtistMapData["edges"]; nodes: ArtistNode[]; active: string; onSelect: (name: string) => void;
  children: ReactNode; range: Filters; revision?: number; sourceID: string; storageKey: string;
  preferences: MapPreferences; onMapChange: (patch: Partial<MapPreferences>) => void;
}) {
  const [genres, setGenres] = useState(() => readGenres(storageKey));
  const [progress, setProgress] = useState<{ lookedUp: number; total: number }>();
  const [error, setError] = useState("");
  const [openTracks, setOpenTracks] = useState<string>();
  const [retryTracks, setRetryTracks] = useState(0);
  const tracks = useCatalog<ArtistTracks>("artist-tracks",
    openTracks === active ? { ...range, artist: active } : null, revision, retryTracks);
  const request = useRef<AbortController | null>(null);
  const canvas = useRef<HTMLElement>(null);
  const [canvasWidth, setCanvasWidth] = useState(0);
  useEffect(() => () => { request.current?.abort(); }, []);
  useEffect(() => {
    const element = canvas.current;
    if (!element || typeof ResizeObserver === "undefined") return;
    const update = () => setCanvasWidth(element.clientWidth);
    const observer = new ResizeObserver(update);
    observer.observe(element);
    update();
    return () => observer.disconnect();
  }, []);

  const missing = nodes.filter(({ name }) => !genres.has(name));
  const assigned = genres.get(active) ?? [];
  const activeGenre = assigned[0] ?? "";
  const graph = useMemo(() => genreGraph(nodes, genres), [nodes, genres]);
  const scale = canvasWidth ? Math.max(.78, Math.min(1, canvasWidth / graph.width)) : 1;
  const points = new Map(graph.hubs.flatMap(hub => hub.nodes.map(node => [node.name, node] as const)));
  const hubs = new Map(graph.hubs.map(hub => [hub.genre, hub]));
  const sharedCredits = edges.slice(0, 40);
  const related = graph.links.flatMap(link => link.a === activeGenre ? [link.b] : link.b === activeGenre ? [link.a] : []);

  function save(next: Map<string, string[]>) {
    const cached = new Map([...next].slice(-400));
    keep(storageKey, JSON.stringify([...cached]));
    setGenres(cached);
  }

  async function lookUpGenres() {
    if (request.current || !missing.length) return;
    const controller = new AbortController();
    request.current = controller;
    setError("");
    setProgress({ lookedUp: 0, total: missing.length });
    const next = new Map(genres);
    try {
      for (const [index, artist] of missing.entries()) {
        const result = await send<{ genres: string[] }>("library/artist-genres", "POST",
          { artist: artist.name, source_id: sourceID }, controller.signal);
        if (controller.signal.aborted) return;
        next.set(artist.name, normalizeGenres(result.genres));
        save(next);
        setProgress({ lookedUp: index + 1, total: missing.length });
      }
    } catch (cause) {
      if (!controller.signal.aborted) setError(cause instanceof Error ? cause.message : "Genre lookup failed. Try again.");
    } finally {
      request.current = null;
      setProgress(undefined);
    }
  }

  function saveArtistGenres(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const value = String(new FormData(event.currentTarget).get("genres") ?? "");
    const next = new Map(genres);
    next.delete(active);
    const tags = normalizeGenres(value.split(","));
    if (tags.length) next.set(active, tags);
    save(next);
  }

  return <>
    <div className="map-display">
      <label className="wall-limit-label">Artists on map<select value={preferences.count} disabled={!!progress}
        onChange={event => onMapChange({ count: Number(event.target.value) as MapPreferences["count"] })}>
        {mapCounts.map(count => <option key={count} value={count}>{count} artists</option>)}
      </select></label>
      <div className="lab-segmented" role="group" aria-label="Map layers">
        <button aria-pressed={preferences.genreLinks} onClick={() => onMapChange({ genreLinks: !preferences.genreLinks })}>Genre links</button>
        <button aria-pressed={preferences.collaborations} onClick={() => onMapChange({ collaborations: !preferences.collaborations })}>Collaboration links</button>
      </div>
    </div>
    <div className="genre-map-tools">
      <div className="genre-map-key" aria-label="Map connections">
        {preferences.genreLinks && <span><i className="genre-key-link" />Shared genre tags</span>}
        {preferences.collaborations && <span><i className="genre-key-credit" />Shared artist credits</span>}
        {canvasWidth > 0 && graph.width * scale - canvasWidth > 1 && <span>Scroll to see the full map.</span>}
      </div>
      {progress
        ? <div className="genre-lookup"><span role="status">Looking up genres ({progress.lookedUp}/{progress.total})</span>
          <button className="settings-button" onClick={() => request.current?.abort()}>Stop</button></div>
        : missing.length > 0 && <div className="genre-lookup"><span>Sends artist names to MusicBrainz.</span>
          <button className="settings-button" onClick={lookUpGenres}>Look up genres</button></div>}
    </div>
    {error && <p className="notice" role="alert">{error}</p>}
    <div className="atlas-layout lab-panel">
      <section ref={canvas} className="atlas-canvas" aria-label="Artist genre map" tabIndex={0}>
        <div className="genre-web-frame" style={{ width: Math.floor(graph.width * scale), height: Math.ceil(graph.height * scale) }}>
          <div className="genre-web" style={{ width: graph.width, height: graph.height, transform: `scale(${scale})` }}>
          <svg viewBox={`0 0 ${graph.width} ${graph.height}`} aria-hidden="true">
            {preferences.genreLinks && graph.links.map(({ a, b, shared }) => <path key={JSON.stringify([a, b])} className="genre-bridge"
              data-active={a === activeGenre || b === activeGenre} strokeWidth={Math.min(5, shared.length + 1)}
              d={webPath(hubs.get(a)!, hubs.get(b)!)} />)}
            {graph.hubs.flatMap(hub => hub.nodes.map(node => <path key={node.name} className="genre-spoke"
              data-active={node.name === active} stroke={hub.color} d={webPath(hub, node)} />))}
            {preferences.collaborations && sharedCredits.map(({ a, b }) => <path key={JSON.stringify([a, b])} className="genre-credit"
              data-active={a === active || b === active} d={webPath(points.get(a)!, points.get(b)!)} />)}
          </svg>
          {graph.hubs.map(hub => <div key={hub.genre} className="genre-hub" data-active={hub.genre === activeGenre}
            style={{ left: hub.x, top: hub.y, "--genre-color": hub.color } as CSSProperties}>
            <span>{genreName(hub.genre)}</span><small>{fmt(hub.nodes.length)} {hub.nodes.length === 1 ? "artist" : "artists"}</small>
          </div>)}
          {graph.hubs.flatMap(hub => hub.nodes.map(node => <button key={node.name} className="genre-artist"
            style={{ left: node.x, top: node.y, "--genre-color": hub.color } as CSSProperties}
            aria-label={`${node.name}, ${playCount(node.plays)}, ${genreName(hub.genre)}`} aria-pressed={node.name === active}
            onClick={() => onSelect(node.name)}><span>{node.name}</span></button>))}
          </div>
        </div>
      </section>
      <aside className="atlas-detail">
        {children}
        <div className="genre-inspector">
          <h3>Genres</h3>
          <p>{assigned.length ? assigned.join(", ") : "Unclassified"}</p>
          {preferences.genreLinks && related.length > 0 && <p>Connected genres: {related.map(genreName).join(", ")}</p>}
          <details key={active}>
            <summary>Edit genres</summary>
            <form onSubmit={saveArtistGenres}>
              <label className="lab-field">Genres, separated by commas<input name="genres" maxLength={505} defaultValue={assigned.join(", ")} /></label>
              <button className="settings-button" disabled={!!progress}>Save genres</button>
            </form>
          </details>
        </div>
        <details className="genre-track-list" key={active} onToggle={event => {
          const open = event.currentTarget.open;
          setOpenTracks(current => open ? active : current === active ? undefined : current);
        }}>
          <summary>Tracks in this timeframe</summary>
          {tracks.error ? <p className="notice" role="alert">{tracks.error} <button className="text-link"
            onClick={() => setRetryTracks(value => value + 1)}>Retry</button></p> : null}
          {tracks.page && <div className="song-breakdown">
            {tracks.page.items.map(track => <div key={JSON.stringify([track.title, track.artists])}>
              <span><strong>{track.title}</strong><small>{track.artists.join(" · ")}</small></span>
              <span>{playCount(track.plays)}</span>
            </div>)}
          </div>}
          {tracks.busy && <p role="status">Loading tracks…</p>}
          {tracks.page?.next_offset != null && <button className="settings-button" disabled={tracks.busy} onClick={tracks.more}>Load more tracks</button>}
        </details>
      </aside>
    </div>
  </>;
}
