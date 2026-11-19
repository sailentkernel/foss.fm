import { useContext, useState } from "react";
import type { ReactNode } from "react";
import type { ArtworkBatch, Listen } from "../api/client";
import { ArtworkImage, PhotoCredit } from "../components/Artwork";
import { fmt } from "../components/Listening";
import { StudioMode } from "../components/Preferences";
import { localTimestamp } from "../model";
import type { Album } from "../model";
import { artistURL } from "./model";
import type { LabArtist } from "./model";
import { wallCounts } from "./preferences";
import type { WallPreferences } from "./preferences";

export type WallArtist = LabArtist & { cover: Album | null };

const sorts = { plays: "Plays", seconds: "Listening time", recent: "Recently played" } as const;
const artworkChoices = { album: "Most-played album cover", photo: "Artist photo", fallback: "Photo, then album cover" } as const;

function Poster({ artist, rank, preferences, artwork, value }: {
  artist: WallArtist; rank: number; preferences: WallPreferences; artwork: ArtworkBatch; value: ReactNode;
}) {
  const [failedPhoto, setFailedPhoto] = useState<string>();
  const photo = artwork.artists[artist.name];
  const album = artist.cover;
  const useCover = preferences.artwork === "album" || preferences.artwork === "fallback" && !!album &&
    (!photo?.image_url || failedPhoto === photo.image_url);
  const credit = !useCover && failedPhoto !== photo?.image_url ? photo : undefined;
  return <article className="wall-entry">
    <a className="artist-poster" href={artistURL(artist.name)}>
      <ArtworkImage kind={useCover ? "album" : "artist"} title={useCover ? album?.title ?? artist.name : artist.name}
        item={useCover && album ? artwork.albums[album.listenID] : useCover ? undefined : photo}
        onImageError={useCover ? undefined : setFailedPhoto} />
      <div><span className="wall-rank">{rank}</span><span><strong>{artist.name}</strong><small>{value}</small></span></div>
    </a>
    <PhotoCredit item={credit} />
  </article>;
}

export function ArtistWall({ wallArtists, count, wallPreferences, onWallChange, artwork, time, zone }: {
  wallArtists: WallArtist[]; count: number; wallPreferences: WallPreferences; onWallChange: (patch: Partial<WallPreferences>) => void;
  artwork: ArtworkBatch; time: (rows: Listen[]) => ReactNode; zone: string;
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
      <p className="wall-artwork-note">Use Online artwork in <a href="#settings">Preferences</a> to look up missing images.</p>
    </details>}
    {wallArtists.length ? <section className={`artist-poster-wall${studio || layout === "list" ? " wall-list-mode" : ""}`}
      data-density={density} data-fit={fit} aria-label={rankLabel}>
      {wallArtists.map((artist, index) => <Poster key={artist.name} artist={artist} rank={index + 1}
        preferences={wallPreferences} artwork={artwork} value={sort === "seconds" ? time(artist.items) : sort === "recent"
          ? localTimestamp(new Date(artist.recent).toISOString(), zone) : `${fmt(artist.plays)} plays`} />)}
    </section> : <p className="lab-empty">No artists played in this timeframe.</p>}
  </>;
}
