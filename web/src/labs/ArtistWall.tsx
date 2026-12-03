import { useContext, useState } from "react";
import type { ReactNode } from "react";
import type { ArtworkBatch } from "../api/client";
import { ArtworkImage, PhotoCredit } from "../components/Artwork";
import { EmptyState, fmt } from "../components/Listening";
import { StudioMode } from "../components/Preferences";
import { localTimestamp, playCount } from "../model";
import type { Album } from "../model";
import { artistURL } from "./model";
import type { LabArtist } from "./model";
import { wallCounts } from "./preferences";
import type { WallPreferences } from "./preferences";

export type WallArtist = LabArtist & { cover: Album | null };

const sorts = { plays: "Plays", seconds: "Listening time", recent: "Recently played" } as const;
const artworkChoices = { album: "Most-played album cover", photo: "Artist photo", fallback: "Photo, then album cover" } as const;

export function WallPoster({ artist, rank, preferences, artwork, value, preview = false }: {
  artist: WallArtist; rank: number; preferences: WallPreferences; artwork: ArtworkBatch; value?: ReactNode; preview?: boolean;
}) {
  const [failedPhoto, setFailedPhoto] = useState<string>();
  const photo = artwork.artists[artist.name];
  const album = artist.cover;
  const useCover = preferences.artwork === "album" || preferences.artwork === "fallback" && !!album &&
    (!photo?.image_url || failedPhoto === photo.image_url);
  const credit = !useCover && failedPhoto !== photo?.image_url ? photo : undefined;
  const Tile = preview ? "div" : "a";
  return <article className="wall-entry">
    <Tile className="artist-poster" href={preview ? undefined : artistURL(artist.name)}>
      <ArtworkImage kind={useCover ? "album" : "artist"} title={useCover ? album?.title ?? artist.name : artist.name}
        item={useCover && album ? artwork.albums[album.listenID] : useCover ? undefined : photo}
        onImageError={useCover ? undefined : setFailedPhoto} />
      <div><span className="wall-rank">{rank}</span><span><strong>{artist.name}</strong>{value !== undefined && <small>{value}</small>}</span></div>
    </Tile>
    {!preview && <PhotoCredit item={credit} />}
  </article>;
}

export function ArtistWall({ wallArtists, count, wallPreferences, onWallChange, artwork, time, zone, pending }: {
  wallArtists: WallArtist[]; count: number; wallPreferences: WallPreferences; onWallChange: (patch: Partial<WallPreferences>) => void;
  artwork: ArtworkBatch; time: (artist: LabArtist) => ReactNode; zone: string; pending: boolean;
}) {
  const studio = useContext(StudioMode);
  const { layout, sort, density, fit } = wallPreferences;
  const rankLabel = sort === "recent" ? "Artists ranked by recency" : `Artists ranked by ${sorts[sort].toLowerCase()}`;
  return <>
    <div className="wall-options">
      <span>Showing {fmt(wallArtists.length)} of {fmt(count)} artists</span>
      <div>
        {!studio && <div className="lab-segmented" role="group" aria-label="Artist wall layout">
          <button aria-pressed={layout === "gallery"} onClick={() => onWallChange({ layout: "gallery" })}>Gallery</button>
          <button aria-pressed={layout === "list"} onClick={() => onWallChange({ layout: "list" })}>List</button>
        </div>}
        <label className="wall-limit-label">Show<select value={wallPreferences.count}
          onChange={event => onWallChange({ count: Number(event.target.value) as WallPreferences["count"] })}>
          {wallCounts.map(n => <option key={n} value={n}>{n} artists</option>)}
        </select></label>
        <label className="wall-limit-label">Sort by<select value={sort}
          onChange={event => onWallChange({ sort: event.target.value as WallPreferences["sort"] })}>
          {Object.entries(sorts).map(([key, name]) => <option key={key} value={key}>{name}</option>)}
        </select></label>
      </div>
    </div>
    {!studio && <details className="wall-display">
      <summary>Artwork and layout</summary>
      <div className="wall-display-fields">
        <label className="lab-field">Artwork source<select value={wallPreferences.artwork}
          onChange={event => onWallChange({ artwork: event.target.value as WallPreferences["artwork"] })}>
          {Object.entries(artworkChoices).map(([key, name]) => <option key={key} value={key}>{name}</option>)}
        </select></label>
        {layout === "gallery" && <label className="lab-field">Gallery density<select value={density}
          onChange={event => onWallChange({ density: event.target.value as WallPreferences["density"] })}>
          <option value="roomy">Roomy</option><option value="compact">Compact</option>
        </select></label>}
        <label className="lab-field">Image fit<select value={fit}
          onChange={event => onWallChange({ fit: event.target.value as WallPreferences["fit"] })}>
          <option value="crop">Fill tile</option><option value="whole">Show full image</option>
        </select></label>
      </div>
      <p className="wall-artwork-note">Administrators can enable online artwork in Server settings.</p>
    </details>}
    {pending ? <p className="notice" role="status">Loading artist rankings…</p> : wallArtists.length ? <section className={`artist-poster-wall lab-panel${studio || layout === "list" ? " wall-list-mode" : ""}`}
      data-density={density} data-fit={fit} aria-label={rankLabel}>
      {wallArtists.map((artist, index) => <WallPoster key={artist.name} artist={artist} rank={index + 1}
        preferences={wallPreferences} artwork={artwork} value={sort === "seconds" ? time(artist) : sort === "recent"
          ? localTimestamp(new Date(artist.recent).toISOString(), zone) : `${playCount(artist.plays)}`} />)}
    </section> : <EmptyState title="No artists played in this timeframe" />}
  </>;
}
