import { useContext, useLayoutEffect, useRef, useState } from "react";
import type { CSSProperties, ReactNode, Ref } from "react";
import type { Activity, ArtworkBatch, Listen } from "../api/client";
import type { Album } from "../model";
import { albumKey, calendarLabel, coverageLabels, label, localTimestamp, playCount } from "../model";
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
      {showCounts && <small className="album-plays">{playCount(album.plays)}</small>}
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
      const photo = artwork.artists[name];
      const fallback = cover && artwork.albums[cover.listenID];
      const useCover = !photo?.image_url && photo?.state !== "hidden" && !!fallback?.image_url;
      return <div className="artist-card" key={name}>
        <a href={artistLink(name)} className={list ? "rotation-row" : "artist-tile"} title={name}>
          {list && <span className="rank-number">{index + 1}</span>}
          <ArtworkImage kind={useCover ? "album" : "artist"} title={useCover ? cover?.title ?? name : name}
            item={useCover ? fallback : photo} />
          <strong>{name}</strong>
          <small>{playCount(plays)}{tracks === undefined ? "" : ` across ${fmt(tracks)} ${tracks === 1 ? "track" : "tracks"}`}</small>
        </a>
        <PhotoCredit item={photo} />
      </div>;
    })}
  </div>;
}

export function ListenTable({ rows, zone, artwork, edit, editListen }: {
  rows: Listen[]; zone: string; artwork: ArtworkBatch; edit?: (row: Listen) => void;
  editListen?: (row: Listen) => void;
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
            {editListen && <button className="text-link listen-edit" onClick={() => editListen(row)}
              aria-label={`Edit play of ${row.title}`}>Edit play</button>}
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
      <small>{playCount(plays)}</small>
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

type ChartTip = { anchor: HTMLAnchorElement; name: string; count: number };

export function DailyChart({ activity, parts, selected, select, otherLink }: {
  activity: Activity;
  parts: Map<string, { names: string[]; segments: { rank: number; name: string; count: number }[] }>;
  selected: string | null;
  select: (day: string) => void;
  otherLink: (day: string, names: string[]) => string;
}) {
  const [hovered, setHovered] = useState<ChartTip | null>(null);
  const [focused, setFocused] = useState<ChartTip | null>(null);
  const tip = hovered ?? focused;
  const tipElement = useRef<HTMLSpanElement>(null);
  const scroller = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const tooltip = tipElement.current;
    const scroll = scroller.current;
    const chart = tooltip?.parentElement;
    if (!tooltip || !scroll || !chart || !tip) return;

    const align = () => {
      const anchor = tip.anchor.getBoundingClientRect();
      const viewport = scroll.getBoundingClientRect();
      const visibleLeft = Math.max(anchor.left, viewport.left);
      const visibleRight = Math.min(anchor.right, viewport.left + scroll.clientWidth);
      tooltip.hidden = visibleRight <= visibleLeft;
      if (tooltip.hidden) return;

      const bounds = chart.getBoundingClientRect();
      const left = (visibleLeft + visibleRight) / 2 - bounds.left - tooltip.offsetWidth / 2;
      tooltip.style.left = `${Math.max(0, Math.min(left, bounds.width - tooltip.offsetWidth))}px`;
      tooltip.style.top = `${anchor.top - bounds.top - 7}px`;
    };

    align();
    scroll.addEventListener("scroll", align);
    const observer = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(align);
    observer?.observe(chart);
    observer?.observe(tip.anchor);
    observer?.observe(tooltip);
    return () => {
      scroll.removeEventListener("scroll", align);
      observer?.disconnect();
    };
  }, [tip]);

  const max = Math.max(20, Math.ceil(Math.max(0, ...activity.days.map((day) => day.plays ?? 0)) / 20) * 20);
  const days = activity.days.map((day) => {
    const { names, segments } = parts.get(day.date) ?? { names: [], segments: [] };
    const links = segments.map(({ rank, name, count }) => {
      const other = rank > names.length;
      return {
        rank: other ? 4 : rank, name: other ? "Other" : name, count,
        href: other ? otherLink(day.date, names) : artistLink(name),
      };
    });
    return { ...day, links, names };
  });
  const groups = [
    { name: "Top artist", color: "#a07e74" },
    { name: "Second artist", color: "#6f8777" },
    { name: "Third artist", color: "#8c7e9b" },
    { name: "Other", color: otherColor },
  ].map((group, index) => ({ ...group, rank: index + 1 }))
    .filter(({ rank }) => days.some(day => rank <= 3 ? day.names.length >= rank : day.links.some(link => link.rank === rank)));

  return <div className="daily-activity">
    <div className="stack-chart-scroll" ref={scroller}>
      <div className="stack-chart" data-short-range={days.length <= 7 || undefined}
        style={{ "--days": days.length } as CSSProperties} aria-label="Daily plays by artist" role="group">
        <div className="stack-axis" aria-hidden="true"><span>{max}</span><span>{max / 2}</span><span>0</span></div>
        <div className="stack-grid" aria-hidden="true"><i/><i/><i/></div>
        <div className="stack-days">
          {days.map((day) => <div className="stack-day" key={day.date}>
            <div className="stack-area">
              {day.scan_status === "unscanned" ? <span className="stack-unscanned" data-coverage="unscanned" title={coverageLabels.unscanned} /> :
                <div className="day-stack" style={{ height: ((day.plays ?? 0) / max * 100) + "%" }}>
                  {day.links.map(({ rank, name, count, href }) => {
                    return <div key={rank} className="stack-part" style={{ flexGrow: count }}>
                      <a className="stack-segment" style={{ background: groups.find(group => group.rank === rank)?.color }}
                        href={href}
                        aria-label={`${name}, ${playCount(count)}, ${label(day.date)}`}
                        onPointerEnter={event => {
                          if (event.pointerType !== "touch") setHovered({ anchor: event.currentTarget, name, count });
                        }}
                        onPointerLeave={() => setHovered(null)}
                        onFocus={event => setFocused({ anchor: event.currentTarget, name, count })}
                        onBlur={() => setFocused(null)} />
                    </div>;
                  })}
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
    {tip && <span className="stack-segment-tip" ref={tipElement} aria-hidden="true">
      <strong>{tip.name}</strong><span>{playCount(tip.count)}</span>
    </span>}
    <div className="chart-legend">
      {groups.map(({ rank, name, color }) => <span key={rank}>
        <i style={{ background: color }} /><span>{name}</span>
      </span>)}
    </div>
    <CoverageKey days={days} />
    {groups.length > 0 && <details className="daily-breakdown">
      <summary>Daily breakdown</summary>
      <div className="scroll-table"><table>
        <caption className="sr-only">Daily plays by artist</caption>
        <thead><tr><th scope="col">Day</th>{groups.map(({ name, rank }) => <th scope="col" key={rank}>{name}</th>)}</tr></thead>
        <tbody>{days.map((day) => <tr key={day.date}><th scope="row">{label(day.date)}</th>
          {groups.map(({ rank }) => {
            const name = day.names[rank - 1];
            const artist = day.links.find(part => part.rank === rank) ?? (name ? { name, count: 0, href: artistLink(name) } : undefined);
            return <td key={rank}>{artist ? <a href={artist.href} className="text-link">
              {rank === 4 ? playCount(artist.count) : `${artist.name} · ${playCount(artist.count)}`}
            </a> : "—"}</td>;
          })}
        </tr>)}</tbody>
      </table></div>
      <p className="notice">Each play counts once, under its highest-ranked artist for that day or under Other.</p>
    </details>}
  </div>;
}
