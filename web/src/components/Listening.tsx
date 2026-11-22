import { useContext } from "react";
import type { CSSProperties, ReactNode, Ref } from "react";
import type { Activity, ArtworkBatch, Listen } from "../api/client";
import type { Album } from "../model";
import { albumKey, artistColor, calendarLabel, coverageLabels, label, localTimestamp, playCount, segments } from "../model";
import { ArtworkImage, PhotoCredit } from "./Artwork";
import { Icon } from "./Shell";
import { StudioMode } from "./Preferences";

export const fmt = (value: number) => value.toLocaleString();
export const artistLink = (name: string) => "#artist?" + new URLSearchParams({ name });
export const albumLink = (key: string, title: string) => "#album?" + new URLSearchParams({ key, title });
export const trackLink = (title: string, artists: string[]) =>
  "#track?" + new URLSearchParams({ key: JSON.stringify([title, artists]) });
export const historyLink = (scope?: { artist: string } | { album: string; title: string } | { track: string; title: string }) =>
  "#history" + (scope ? "?" + new URLSearchParams(scope) : "");

export function SectionHeading({ title, children }: { title: string; children?: ReactNode }) {
  return <div className="section-heading"><h2>{title}</h2>{children}</div>;
}

export function EmptyState({ title, children }: { title: string; children?: ReactNode }) {
  return <div className="empty-state"><h3>{title}</h3>{children}</div>;
}

export function SearchBox({ value, onChange, label, placeholder, inputRef, maxLength = 100 }: {
  value: string;
  onChange: (value: string) => void;
  label: string;
  placeholder: string;
  inputRef?: Ref<HTMLInputElement>;
  maxLength?: number;
}) {
  return <form className="feed-search" role="search" onSubmit={(event) => event.preventDefault()}>
    <Icon name="search" />
    <input aria-label={label} type="search" ref={inputRef} value={value} placeholder={placeholder} maxLength={maxLength}
      onChange={(event) => onChange(event.target.value)} />
  </form>;
}

export function ArtistLinks({ names }: { names: string[] }) {
  return <>{names.map((name, i) => <span key={name}>{i > 0 && " · "}<a href={artistLink(name)}>{name}</a></span>)}</>;
}

export type AlbumLayout = "shelf" | "library" | "table";

export function AlbumCollection({ albums, artwork, layout = "shelf", showCounts = true }: {
  albums: Album[]; artwork: ArtworkBatch; layout?: AlbumLayout; showCounts?: boolean;
}) {
  if (layout === "table") return <table className="studio-albums">
    <caption className="sr-only">Albums</caption>
    <thead><tr><th scope="col">Album</th><th scope="col">Artist</th>{showCounts && <th scope="col">Plays</th>}</tr></thead>
    <tbody>{albums.map((album) => <tr key={album.key}>
      <td><a href={albumLink(album.key, album.title)}>{album.title}</a></td>
      <td><ArtistLinks names={album.artists} /></td>
      {showCounts && <td className="studio-album-plays">{fmt(album.plays)}</td>}
    </tr>)}</tbody>
  </table>;

  return <div className={layout === "library" ? "album-library" : "album-shelf"}>
    {albums.map((album) => <article className="album-card" key={album.key}>
      <a className="sleeve" href={albumLink(album.key, album.title)} aria-label={album.title + " album"}>
        <ArtworkImage title={album.title} item={artwork.albums[album.listenID]} />
      </a>
      <a className="album-title" href={albumLink(album.key, album.title)}>{album.title}</a>
      <small className="album-artist"><ArtistLinks names={album.artists} /></small>
      {showCounts && <small className="album-plays">{fmt(album.plays)} plays</small>}
    </article>)}
  </div>;
}

export function ArtistCards({ entries, artwork, list = false }: {
  entries: { name: string; plays: number; tracks?: number; cover?: Album | null }[];
  artwork: ArtworkBatch;
  list?: boolean;
}) {
  return <div className={list ? "artist-ranking" : "artist-grid"}>
    {entries.map(({ name, plays, tracks, cover }, index) => {
      const photo = cover === undefined ? artwork.artists[name] : undefined;
      return <div className="artist-card" key={name}>
        <a href={artistLink(name)} className={list ? "rotation-row" : "artist-tile"} title={name}>
          {list && <span className="rank-number">{index + 1}</span>}
          <ArtworkImage kind={cover ? "album" : "artist"} title={cover?.title ?? name}
            item={cover ? artwork.albums[cover.listenID] : photo} />
          <strong>{name}</strong>
          <small>{fmt(plays)} plays{tracks === undefined ? "" : ` across ${fmt(tracks)} tracks`}</small>
        </a>
        <PhotoCredit item={photo} />
      </div>;
    })}
  </div>;
}

export function ListenTable({ rows, zone, artwork, edit }: {
  rows: Listen[]; zone: string; artwork: ArtworkBatch; edit?: (row: Listen) => void;
}) {
  const studio = useContext(StudioMode);
  return <table className="track-table">
    <caption className="sr-only">Listening history</caption>
    <thead><tr><th scope="col">Track</th><th scope="col">Album</th><th scope="col">Played</th><th scope="col">Length</th></tr></thead>
    <tbody>{rows.map((row) => {
      const href = row.album ? albumLink(albumKey(row), row.album) : undefined;
      const cover = <ArtworkImage title={row.album ?? row.title} item={artwork.albums[row.id]} />;
      const seconds = row.duration_seconds ?? row.track_length_seconds;
      return <tr key={row.id}>
        <td><div className="track-cell">
          {!studio && <span className="track-thumb">
            {href ? <a href={href} aria-label={row.album + " album"}>{cover}</a> : cover}
            {edit && row.album && artwork.albums[row.id] && <button className="thumb-edit" onClick={() => edit(row)}
              aria-label={`Edit artwork for ${row.album}`}><Icon name="edit" /></button>}
          </span>}
          <div className="track-name"><strong><a href={trackLink(row.title, row.artists)}>{row.title}</a></strong><small><ArtistLinks names={row.artists} /></small>
            {href && <small className="mobile-album"><a href={href}>{row.album}</a></small>}
          </div>
        </div></td>
        <td>{href ? <a href={href}>{row.album}</a> : <span>Album not supplied</span>}</td>
        <td><time dateTime={row.played_at}>{localTimestamp(row.played_at, zone)}</time></td>
        <td>{seconds == null ? (
          <span title="Duration unavailable">
            <span aria-hidden="true">—</span>
            <span className="sr-only">Duration unavailable</span>
          </span>
        ) : (row.duration_seconds === null ? "≈" : "") + `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`}</td>
      </tr>;
    })}</tbody>
  </table>;
}

export function TrackRanks({ entries, artwork }: { entries: { row: Pick<Listen, "id" | "title" | "artists" | "album">; plays: number }[]; artwork: ArtworkBatch }) {
  const studio = useContext(StudioMode);
  return <div className="top-track-list">
    {entries.map(({ row, plays }, i) => <div className="top-track-row" key={row.id}>
      <span className="rank-number">{i + 1}</span>
      {!studio && <span className="track-thumb"><ArtworkImage title={row.album ?? row.title} item={artwork.albums[row.id]} /></span>}
      <div className="track-name">
        <strong><a href={trackLink(row.title, row.artists)}>{row.title}</a></strong>
        <small><ArtistLinks names={row.artists} /></small>
      </div>
      <small>{fmt(plays)} plays</small>
    </div>)}
  </div>;
}

const otherColor = "#93968f";

export function CoverageKey({ days }: { days: ReadonlyArray<Pick<Activity["days"][number], "scan_status">> }) {
  const statuses = (["unscanned", "partial"] as const).filter(status => days.some(day => day.scan_status === status));
  if (!statuses.length) return null;
  return <ul className="coverage-key" aria-label="Listening history coverage">
    {statuses.map(status => <li key={status}><span className="coverage-swatch" data-coverage={status} aria-hidden="true" />
      {coverageLabels[status]}</li>)}
  </ul>;
}

export function DailyChart({ activity, byDay, names, selected, select, otherLink }: {
  activity: Activity;
  byDay: Map<string, Listen[]>;
  names: string[];
  selected: string | null;
  select: (day: string) => void;
  otherLink: (day?: string) => string;
}) {
  const max = Math.max(20, Math.ceil(Math.max(0, ...activity.days.map((day) => day.plays ?? 0)) / 20) * 20);
  const days = activity.days.map((day) => ({ ...day, parts: segments(byDay.get(day.date) ?? [], names) }));
  const groups = names.map((name, i) => ({ name, rank: i + 1, color: artistColor(name) }));
  const otherRank = names.length + 1;
  if (days.some((day) => day.parts.some((part) => part.rank === otherRank)))
    groups.push({ name: "Other", rank: otherRank, color: otherColor });

  function destination(rank: number, name: string, content: ReactNode, day?: string, className?: string, style?: CSSProperties, title?: string) {
    return <a className={className} style={style} title={title} aria-label={title}
      href={rank === otherRank ? otherLink(day) : artistLink(name)}>{content}</a>;
  }

  return <div className="daily-activity">
    <div className="stack-chart-scroll">
      <div className="stack-chart" style={{ "--days": days.length } as CSSProperties} aria-label="Daily plays by artist" role="group">
        <div className="stack-axis" aria-hidden="true"><span>{max}</span><span>{max / 2}</span><span>0</span></div>
        <div className="stack-grid" aria-hidden="true"><i/><i/><i/></div>
        <div className="stack-days">
          {days.map((day) => <div className="stack-day" key={day.date}>
            <div className="stack-area">
              {day.scan_status === "unscanned" ? <span className="stack-unscanned" data-coverage="unscanned" title={coverageLabels.unscanned} /> :
                <div className="day-stack" style={{ height: ((day.plays ?? 0) / max * 100) + "%" }}>
                  {day.parts.map(({ rank, name, count }) => <div key={rank} className="stack-part" style={{ flexGrow: count }}>
                    {destination(rank, name, <span className="stack-segment-tip" aria-hidden="true">
                        <strong>{rank === otherRank ? "Other" : name}</strong><span>{playCount(count)}</span>
                      </span>, day.date, "stack-segment",
                      { background: groups[rank - 1]?.color }, `${rank === otherRank ? "Other" : name}, ${playCount(count)}, ${label(day.date)}`)}
                  </div>)}
                </div>}
            </div>
            <button className="chart-day" aria-pressed={selected === day.date} disabled={day.scan_status === "unscanned"}
              data-coverage={day.scan_status}
              aria-label={`${label(day.date)}, ${day.plays === null ? coverageLabels.unscanned : playCount(day.plays) + ", " + coverageLabels[day.scan_status]}`}
              onClick={() => select(day.date)}>
              {days.length > 7 ? Number(day.date.slice(-2)) :
                calendarLabel(day.date, { weekday: "short" })}
            </button>
          </div>)}
        </div>
      </div>
    </div>
    <div className="chart-legend">
      {groups.map(({ rank, name, color }) => <span key={rank}>
        {destination(rank, name, <><i style={{ background: color }} />{name}</>)}
      </span>)}
    </div>
    <CoverageKey days={days} />
    {groups.length > 0 && <details className="daily-breakdown">
      <summary>Daily breakdown</summary>
      <div className="scroll-table"><table>
        <caption className="sr-only">Daily plays by artist</caption>
        <thead><tr><th scope="col">Day</th>{groups.map(({ name, rank }) => <th scope="col" key={rank}>{name}</th>)}</tr></thead>
        <tbody>{days.map((day) => <tr key={day.date}><th scope="row">{label(day.date)}</th>
          {groups.map(({ rank, name }) => {
            const count = day.parts.find((part) => part.rank === rank)?.count ?? 0;
            return <td key={rank}>{count ? destination(rank, name, count, day.date, "text-link", undefined,
              `${playCount(count)}, ${name}, ${label(day.date)}`) : day.scan_status === "unscanned" ? "—" : "0"}</td>;
          })}
        </tr>)}</tbody>
      </table></div>
      <p className="notice">Each play is assigned to its highest-ranked credited artist.</p>
    </details>}
  </div>;
}
