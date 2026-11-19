import { useMemo, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { Listen } from "../api/client";
import { fmt } from "../components/Listening";
import { binary, duration } from "../model";
import { packBubbles } from "./artist-graph";
import { artistURL, contrast, palette } from "./model";

function artistTotals(rows: Listen[]) {
  const byArtist = new Map<string, Listen[]>();
  for (const row of rows) {
    for (const artist of row.artists) {
      const items = byArtist.get(artist);
      if (items) items.push(row);
      else byArtist.set(artist, [row]);
    }
  }
  return [...byArtist].map(([name, items]) => ({ name, items, plays: items.length, seconds: duration(items).seconds }));
}

function percentage(value: number, total: number) {
  const percent = value / total * 100;
  return percent > 0 && percent < .1 ? "<0.1%" : `${percent.toLocaleString(undefined, { maximumFractionDigits: 1 })}%`;
}

const measures = { plays: "Plays", seconds: "Listening time" } as const;

export function ArtistBubbles({ rows, artistArt, artistCredit, time }: {
  rows: Listen[]; artistArt: (name: string) => ReactNode; artistCredit: (name: string) => ReactNode; time: (rows: Listen[]) => ReactNode;
}) {
  const [measure, setMeasure] = useState<keyof typeof measures>("plays");
  const [selected, setSelected] = useState("");
  const totals = useMemo(() => artistTotals(rows), [rows]);
  const colorOrder = useMemo(() => new Map(totals.map(({ name }, i) => [name, palette[i % palette.length]])), [totals]);
  const total = totals.reduce((sum, entry) => sum + entry[measure], 0);
  const ranked = totals.filter(entry => entry[measure] > 0).sort((a, b) => b[measure] - a[measure] || binary(a.name, b.name));
  const list = ranked.slice(0, 12);
  const active = list.find(artist => artist.name === selected) ?? list[0];
  const graph = packBubbles(list.map(entry => entry[measure]));

  return <>
    <div className="bubble-tools">
      <div className="lab-segmented" role="group" aria-label="Bubble size">
        {Object.entries(measures).map(([value, label]) => <button key={value} aria-pressed={measure === value}
          onClick={() => setMeasure(value as keyof typeof measures)}>{label}</button>)}
      </div>
      {list.length > 0 && <p>Showing {fmt(list.length)} of {fmt(ranked.length)} artists</p>}
    </div>
    {!active ? <p className="notice" role="status">
      {rows.length ? "No listening durations in this timeframe. Choose Plays to compare artists." : "No artists played in this timeframe."}
    </p> : <>
      <div className="bubble-studio">
        <section className="bubble-field" aria-label="Artist bubble chart">
          <div className="bubble-pack" style={{ aspectRatio: `${graph.width} / ${graph.height}`, maxWidth: graph.width * 1.18 }}>
            {list.map((artist, index) => {
              const point = graph.placed[index];
              const share = percentage(artist[measure], total);
              const fill = colorOrder.get(artist.name)!;
              const size = point.radius * 2 / graph.width * 100;
              return <button key={artist.name} className="live-bubble" data-small={point.radius < 49}
                style={{ "--bubble-fill": fill, "--bubble-ink": contrast(fill, "#000000") >= 4.5 ? "#000000" : "#ffffff",
                  left: `${(point.x - graph.left) / graph.width * 100}%`, top: `${(point.y - graph.top) / graph.height * 100}%`, width: `${size}%` } as CSSProperties}
                title={`${artist.name} (${share})`} aria-label={`${artist.name}, ${share}`} aria-pressed={active.name === artist.name}
                onClick={() => setSelected(artist.name)}>
                <strong>{artist.name}</strong><span>{share}</span>
              </button>;
            })}
          </div>
        </section>
        <section className="bubble-breakdown">
          <h2>Artist shares</h2>
          <div className="bubble-inspector">
            <a className="bubble-inspector-photo" href={artistURL(active.name)} aria-label={`${active.name} profile`}>{artistArt(active.name)}</a>
            <div>
              <a className="bubble-inspector-name" href={artistURL(active.name)}>{active.name}</a>
              <p>{fmt(active.plays)} plays <span>·</span> {time(active.items)}</p>
              {artistCredit(active.name)}
            </div>
          </div>
          <div className="bubble-shares">
            {list.map(artist => <button key={artist.name} className="bubble-share-row" aria-pressed={artist.name === active.name}
              onClick={() => setSelected(artist.name)}>
              <span className="bubble-share-name"><i style={{ background: colorOrder.get(artist.name) }} />{artist.name}</span>
              <span>{percentage(artist[measure], total)}</span>
              <span className="bubble-share-track" aria-hidden="true"><i style={{ width: `${artist[measure] / list[0][measure] * 100}%`, background: colorOrder.get(artist.name) }} /></span>
            </button>)}
          </div>
        </section>
      </div>
      <p className="lab-footnote">Shares use all credited {measure === "plays" ? "plays" : "listening time"} in this timeframe.
        Collaborations count for each credited artist.{measure === "seconds" && " Plays without a duration or estimate are excluded."}</p>
    </>}
  </>;
}
