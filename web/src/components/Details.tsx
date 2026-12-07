import { Icon } from "./Shell";
import { useEffect, useMemo, useRef } from "react";
import type { ReactNode } from "react";
import type { Activity, Listen } from "../api/client";
import { coverageLabels, playCount, artists, duration, label, listeningTime, localDay } from "../model";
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
export function ArtistList({
  rows,
  selected,
  names,
}: {
  rows: Listen[];
  selected?: string;
  names?: string[];
}) {
  const selection = names ? JSON.stringify(names) : "";
  const list = useMemo(() => artists(rows, selection ? new Set<string>(JSON.parse(selection)) : undefined), [rows, selection]);
  return (
    <>
      <p className="notice">
        Each credited artist receives a play. Collaboration credits can exceed
        the number of listens.
      </p>
      {list.map((a, i) => (
        <details
          className="artist-disclosure"
          key={a.name}
          open={a.name === selected || undefined}
        >
          <summary>
            <span className="rank-number">{i + 1}</span>
            <span className="disclosure-name">
              <strong>{a.name}</strong>
            </span>
            <span>{playCount(a.plays)}</span>
          </summary>
          <div className="song-breakdown">
            {a.songs.map((s) => (
              <div key={JSON.stringify([s.title, s.artists])}>
                <span>
                  <strong>{s.title}</strong>
                  <small>{s.artists.join(" · ")}</small>
                </span>
                <span>{playCount(s.plays)}</span>
              </div>
            ))}
          </div>
        </details>
      ))}
    </>
  );
}
export function Details({
  day,
  rows,
  status,
  onClose,
  unit,
  zone,
  children,
  onToggleTime,
}: {
  day: string;
  rows: Listen[];
  status: Activity["days"][number]["scan_status"];
  onClose: () => void;
  unit: string;
  zone: string;
  children?: ReactNode;
  onToggleTime: () => void;
}) {
  const list = rows.filter((r) => localDay(r.played_at, zone) === day),
    ranked = artists(list),
    time = duration(list);
  return (
    <Dialog title={label(day) + " · listening"} onClose={onClose}>
      <p className="dialog-intro">
        {status === "unscanned"
          ? coverageLabels.unscanned
          : `${playCount(list.length)} · ${ranked.length} ${ranked.length === 1 ? "artist" : "artists"} · ${coverageLabels[status]}`}
      </p>
      {children}
      {status !== "unscanned" && list.length > 0 && (
        <>
          <p className="notice">
            {time.known || time.estimated
              ? <button className="time-value-toggle" onClick={onToggleTime}
                aria-label={"Show listening time in " + (unit === "hours" ? "minutes" : "hours")}>
                {time.estimated ? "≈ " : ""}{listeningTime(time.seconds, unit)}
              </button>
              : "Listening time unavailable"}
            {time.estimated > 0 && ` · ${fmt(time.estimated)} estimated from track length`}
            {time.missing > 0 && ` · ${missingTime(time.missing)}`}
          </p>
          <h3>The day’s top three</h3>
          <ArtistList
            rows={list}
            names={ranked.slice(0, 3).map((a) => a.name)}
          />
          <details className="others-disclosure" open>
            <summary>Others · {Math.max(0, ranked.length - 3)} artists</summary>
            {ranked.slice(3).map((a) => (
              <details className="artist-disclosure" key={a.name}>
                <summary>
                  {a.name} · {playCount(a.plays)}
                </summary>
                <div className="song-breakdown">
                  {a.songs.map((s) => (
                    <div key={JSON.stringify([s.title, s.artists])}>
                      <span>{s.title}</span>
                      <span>{playCount(s.plays)}</span>
                    </div>
                  ))}
                </div>
              </details>
            ))}
          </details>
        </>
      )}
    </Dialog>
  );
}
