import type { CSSProperties, ReactNode } from "react";
import type { Listen } from "../api/client";
import { artists, connections, localDay, shift } from "../model";
import { contrast, datesBetween, palette } from "./model";

const weekday = (day: string) => (new Date(day + "T12:00:00Z").getUTCDay() + 6) % 7;
const initials = (name: string) => name.trim().split(/\s+/).slice(0, 2).map(word => Array.from(word)[0]).join("");
const inkOn = (fill: string) => contrast(fill, "#000000") >= contrast(fill, "#ffffff") ? "#000000" : "#ffffff";

export function previewData(rows: Listen[], zone: string) {
  if (!rows.length) return null;

  // The history API returns newest plays first. Only the calendar and plot need per-day data.
  const last = localDay(rows[0].played_at, zone);
  const first = shift(last, -77 - weekday(last));
  const cutoff = Date.parse(first) - 86400000;
  const byDay = new Map<string, Listen[]>();
  for (const row of rows) {
    if (Date.parse(row.played_at) < cutoff) break;
    const date = localDay(row.played_at, zone);
    if (date < first) continue;
    if (!byDay.has(date)) byDay.set(date, []);
    byDay.get(date)!.push(row);
  }

  const ranked = artists(rows).slice(0, 8);
  const names = new Set(ranked.map(({ name }) => name));
  const edges = connections(rows.filter(row => row.artists.filter(name => names.has(name)).length > 1));
  return { first, last, byDay, ranked, edges };
}

type PreviewData = NonNullable<ReturnType<typeof previewData>>;

export function ExperimentPreview({ experiment, data, artistArt }: {
  experiment: string; data: PreviewData; artistArt: (name: string) => ReactNode;
}) {
  switch (experiment) {
    case "activity": return <ActivityPreview {...data} />;
    case "pixels": return <MonthPreview {...data} />;
    case "velocity": return <VelocityPreview {...data} />;
    case "atlas": return <MapPreview {...data} />;
    case "bubbles": return <BubblesPreview ranked={data.ranked} />;
    case "wall": return <div className="experiment-wall">{data.ranked.slice(0, 3).map(({ name }, index) => (
      <div className="experiment-wall-print" key={name} style={{
        "--print-color": palette[index], "--print-ink": inkOn(palette[index]),
      } as CSSProperties}>
        {artistArt(name)}<span>{name}</span>
      </div>
    ))}</div>;
    default: return null;
  }
}

function ActivityPreview({ first, last, byDay }: PreviewData) {
  const dates = datesBetween(first, shift(first, 84));
  const peak = Math.max(1, ...Array.from(byDay.values(), plays => plays.length));
  return <div className="experiment-heatmap">
    <div className="experiment-heatmap-weekdays"><span>M</span><span>W</span><span>F</span></div>
    <div className="activity-preview">
      {dates.map((date, index) => <i key={date} data-level={Math.ceil((byDay.get(date)?.length ?? 0) / peak * 4)}
        data-future={date > last || undefined} style={{ "--week": Math.floor(index / 7) } as CSSProperties} />)}
    </div>
  </div>;
}

function MonthPreview({ last, byDay }: PreviewData) {
  const month = last.slice(0, 7) + "-01";
  const next = shift(month, 31).slice(0, 7) + "-01";
  const dates = datesBetween(month, next);
  const peak = Math.max(1, ...dates.map(date => byDay.get(date)?.length ?? 0));
  const title = new Date(month + "T12:00:00Z").toLocaleDateString("en-GB", { month: "long", year: "numeric", timeZone: "UTC" });
  return <div className="experiment-month">
    <p>{title}</p>
    <div className="experiment-month-grid">
      {Array.from({ length: weekday(month) }, (_, index) => <span key={index} />)}
      {dates.map(date => {
        const plays = byDay.get(date)?.length ?? 0;
        return <span key={date} data-played={plays > 0 || undefined}
          style={{ "--day-fill": `${plays ? 14 + plays / peak * 24 : 0}%` } as CSSProperties}>{Number(date.slice(-2))}</span>;
      })}
    </div>
  </div>;
}

function VelocityPreview({ byDay, last }: PreviewData) {
  const dates = datesBetween([...byDay.keys()].sort()[0] ?? last, shift(last, 1));
  const recent = artists([...byDay.values()].flat()).slice(0, 3);
  const series = recent.map(({ name }) => {
    let total = 0;
    const values = dates.map(day => {
      total += byDay.get(day)?.filter(row => row.artists.includes(name)).length ?? 0;
      return total;
    });
    return { name, total, values: [0, ...values] };
  });
  const peak = Math.max(1, ...series.map(line => line.total));
  const x = (index: number) => 20 + index / dates.length * 340;
  const y = (plays: number) => 138 - plays / peak * 110;
  return <div className="experiment-velocity">
    <svg viewBox="0 0 380 156">
      {[0, .25, .5, .75, 1].map(level => <line className="lab-grid-line" key={level}
        x1="20" x2="360" y1={y(peak * level)} y2={y(peak * level)} />)}
      <line className="experiment-playhead" x1="20" x2="20" y1="18" y2="138" />
      {series.map(({ name, total, values }, index) => (
        <g key={name} stroke={palette[index]}>
          <polyline fill="none" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round"
            points={values.map((value, i) => `${x(i)},${y(value)}`).join(" ")} />
          <circle cx={x(dates.length)} cy={y(total)} r="4" fill={palette[index]} />
        </g>
      ))}
    </svg>
    <div className="experiment-velocity-legend">
      {series.map(({ name }, index) => <span key={name}><i style={{ background: palette[index] }} />{name}</span>)}
    </div>
  </div>;
}

function BubblesPreview({ ranked }: Pick<PreviewData, "ranked">) {
  const order = [2, 1, 3, 0, 4];
  const drift = [0, -6, 6, -9, 9];
  return <div className="experiment-bubbles">{ranked.slice(0, 5).map(({ name, plays }, index) => (
    <span key={name} style={{
      background: palette[index], color: inkOn(palette[index]), order: order[index],
      "--bubble-size": `${17 + Math.sqrt(plays / ranked[0].plays) * 12}%`,
      "--bubble-drift": `${drift[index]}px`, "--bubble-rise": index % 2 ? "12px" : "-12px",
      "--bubble-rest": index % 2 ? "8px" : "-5px",
    } as CSSProperties}>{initials(name)}</span>
  ))}</div>;
}

function MapPreview({ ranked, edges }: PreviewData) {
  const points = ranked.map(({ name, plays }, index) => {
    const angle = (index - 1) / Math.max(1, ranked.length - 1) * Math.PI * 2 - .4;
    return {
      name, radius: 13 + 10 * Math.sqrt(plays / ranked[0].plays),
      x: ranked.length === 2 ? 130 + index * 120 : index ? 190 + Math.cos(angle) * 132 : 190,
      y: ranked.length === 2 || !index ? 92 : 92 + Math.sin(angle) * 61,
    };
  });
  const byArtist = new Map(points.map(point => [point.name, point]));
  return <svg viewBox="0 0 380 184" className="experiment-map">
    <g className="experiment-map-graph">
      {edges.map(({ a, b, plays }) => {
        const from = byArtist.get(a), to = byArtist.get(b);
        return from && to && a !== b && <line key={JSON.stringify([a, b])}
          x1={from.x} y1={from.y} x2={to.x} y2={to.y} strokeWidth={Math.min(3.5, 1 + Math.log2(plays + 1))} />;
      })}
      {points.map(({ name, radius, x, y }, index) => {
        const fill = palette[index % palette.length];
        return <g key={name}>
          <circle cx={x} cy={y} r={radius} fill={fill} />
          <text x={x} y={y} dominantBaseline="central" textAnchor="middle" fill={inkOn(fill)}>{initials(name)}</text>
        </g>;
      })}
    </g>
  </svg>;
}
