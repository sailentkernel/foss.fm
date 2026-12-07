import { Icon } from "./Shell";
import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import type { Activity, ListeningBreakdown } from "../api/client";
import { coverageLabels, playCount, label, listeningTime } from "../model";
import { fmt } from "./Listening";

export const missingTime = (n: number) => `${fmt(n)} ${n === 1 ? "listen" : "listens"} without duration`;
export function Dialog({
  title,
  children,
  onClose,
  busy = false,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  busy?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const prior = document.activeElement as HTMLElement;
    const dialog = ref.current;
    dialog?.showModal();
    return () => { dialog?.close(); prior?.focus(); };
  }, []);
  return (
    <dialog ref={ref} onCancel={(event) => {
      event.preventDefault();
      if (!busy) onClose();
    }} aria-labelledby="detail-title">
      <button
        className="dialog-close"
        onClick={onClose}
        disabled={busy}
        aria-label="Close detail"
      >
        <Icon name="close" />
      </button>
      <div className="dialog-content">
        <h2 id="detail-title">{title}</h2>
        {children}
      </div>
    </dialog>
  );
}
type DayArtist = ListeningBreakdown["artists"][number];

function ArtistSongs({ artist, rank }: { artist: DayArtist; rank?: number }) {
  const [open, setOpen] = useState(false);
  return <details className="artist-disclosure" onToggle={event => setOpen(event.currentTarget.open)}>
    {rank === undefined
      ? <summary>{artist.name} · {playCount(artist.plays)}</summary>
      : <summary>
        <span className="rank-number">{rank}</span>
        <span className="disclosure-name"><strong>{artist.name}</strong></span>
        <span>{playCount(artist.plays)}</span>
      </summary>}
    {open && <div className="song-breakdown">
      {artist.songs?.map(song => <div key={JSON.stringify([song.title, song.artists])}>
        <span>{rank === undefined ? song.title : <><strong>{song.title}</strong><small>{song.artists.join(" · ")}</small></>}</span>
        <span>{playCount(song.plays)}</span>
      </div>)}
    </div>}
  </details>;
}

export function Details({ day, breakdown, status, onClose, unit, children, onToggleTime }: {
  day: string;
  breakdown: ListeningBreakdown;
  status: Activity["days"][number]["scan_status"];
  onClose: () => void;
  unit: string;
  children?: ReactNode;
  onToggleTime: () => void;
}) {
  const { artists, plays, seconds, known, estimated } = breakdown;
  const missing = plays - known - estimated;
  return (
    <Dialog title={label(day) + " · listening"} onClose={onClose}>
      <p className="dialog-intro">
        {status === "unscanned"
          ? coverageLabels.unscanned
          : `${playCount(plays)} · ${artists.length} ${artists.length === 1 ? "artist" : "artists"} · ${coverageLabels[status]}`}
      </p>
      {children}
      {status !== "unscanned" && plays > 0 && <>
        <p className="notice">
          {known || estimated
            ? <button className="time-value-toggle" onClick={onToggleTime}
              aria-label={"Show listening time in " + (unit === "hours" ? "minutes" : "hours")}>
              {estimated ? "≈ " : ""}{listeningTime(seconds, unit)}
            </button>
            : "Listening time unavailable"}
          {estimated > 0 && ` · ${fmt(estimated)} estimated from track length`}
          {missing > 0 && ` · ${missingTime(missing)}`}
        </p>
        <h3>The day’s top three</h3>
        <p className="notice">Each credited artist receives a play. Collaboration credits can exceed the number of listens.</p>
        {artists.slice(0, 3).map((artist, index) => <ArtistSongs key={artist.name} artist={artist} rank={index + 1} />)}
        <details className="others-disclosure" open>
          <summary>Others · {Math.max(0, artists.length - 3)} artists</summary>
          {artists.slice(3).map(artist => <ArtistSongs key={artist.name} artist={artist} />)}
        </details>
      </>}
    </Dialog>
  );
}
