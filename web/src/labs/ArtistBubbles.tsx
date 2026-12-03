import { useContext, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { CatalogArtists } from "../api/client";
import { EmptyState, fmt } from "../components/Listening";
import { artistColor, playCount } from "../model";
import { StudioMode } from "../components/Preferences";
import { packBubbles } from "./artist-graph";
import { artistURL, contrast } from "./model";
import type { BubbleMeasure } from "./preferences";

function percentage(value: number, total: number) {
  const percent = value / total * 100;
  return percent > 0 && percent < .1 ? "<0.1%" : `${percent.toLocaleString(undefined, { maximumFractionDigits: 1 })}%`;
}

const measures = { plays: "Plays", seconds: "Listening time" } as const;

export function ArtistBubbles({ artistArt, artistCredit, time, page, pending, measure, onMeasure }: {
  artistArt: (name: string) => ReactNode; artistCredit: (name: string) => ReactNode;
  time: (artist: CatalogArtists["items"][number]) => ReactNode;
  page?: CatalogArtists; pending: boolean; measure: BubbleMeasure; onMeasure: (measure: BubbleMeasure) => void;
}) {
  const studio = useContext(StudioMode);
  const [selected, setSelected] = useState("");
  const { items: list = [], count = 0, total = 0, total_count: totalCount = 0 } = page ?? {};
  const active = list.find(artist => artist.name === selected) ?? list[0];
  const graph = packBubbles(list.map(entry => entry[measure]));

  return <>
    <div className="bubble-tools">
      <div className="lab-segmented" role="group" aria-label="Bubble size">
        {Object.entries(measures).map(([value, label]) => <button key={value} aria-pressed={measure === value}
          onClick={() => onMeasure(value as BubbleMeasure)}>{label}</button>)}
      </div>
      {list.length > 0 && <p>Showing {fmt(list.length)} of {fmt(count)} artists</p>}
    </div>
    {pending ? <p className="notice" role="status">Loading artist shares…</p> : !active ? <EmptyState title={totalCount ? "No listening durations in this timeframe" : "No artists played in this timeframe"}>
      {totalCount > 0 && <p>Choose Plays to compare artists.</p>}
    </EmptyState> : <>
      <div className="bubble-studio">
        <section className="bubble-field lab-panel" aria-label="Artist bubble chart">
          <div className="bubble-pack" style={{ aspectRatio: `${graph.width} / ${graph.height}`, maxWidth: graph.width * 1.18 }}>
            {list.map((artist, index) => {
              const point = graph.placed[index];
              const share = percentage(artist[measure], total);
              const fill = artistColor(artist.name);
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
            {!studio && <a className="bubble-inspector-photo" href={artistURL(active.name)} aria-label={`${active.name} profile`}>{artistArt(active.name)}</a>}
            <div>
              <a className="bubble-inspector-name" href={artistURL(active.name)}>{active.name}</a>
              <p>{playCount(active.plays)} <span>·</span> {time(active)}</p>
              {artistCredit(active.name)}
            </div>
          </div>
          <div className="bubble-shares">
            {list.map(artist => <button key={artist.name} className="bubble-share-row" aria-pressed={artist.name === active.name}
              onClick={() => setSelected(artist.name)}>
              <span className="bubble-share-name"><i style={{ background: artistColor(artist.name) }} />{artist.name}</span>
              <span>{percentage(artist[measure], total)}</span>
              <span className="bubble-share-track" aria-hidden="true"><i style={{ width: `${artist[measure] / list[0][measure] * 100}%`, background: artistColor(artist.name) }} /></span>
            </button>)}
          </div>
        </section>
      </div>
      <p className="lab-footnote">Shares use all credited {measure === "plays" ? "plays" : "listening time"} in this timeframe.
        Collaborations count for each credited artist.{measure === "seconds" && " Plays without a duration or estimate are excluded."}</p>
    </>}
  </>;
}
