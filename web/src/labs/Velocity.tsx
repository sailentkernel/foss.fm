import { memo, useEffect, useMemo, useState } from "react";
import type { CSSProperties } from "react";
import { getPlayData } from "../api/client";
import type { Velocity as VelocityResponse } from "../api/client";
import { EmptyState, fmt } from "../components/Listening";
import { artistColor, label, playCount, shift } from "../model";
import { artistURL, datesBetween } from "./model";
import type { VelocityPeriod } from "./preferences";

export const velocityPresetsLabels = {
  "7": "Last 7 days", "30": "Last 30 days", "90": "Last 90 days", "365": "Last 365 days", custom: "Custom dates",
} satisfies Record<VelocityPeriod["preset"], string>;

export function Velocity({ today, zone, revision, period, onPeriodChange }: {
  today: string; zone: string; revision?: number; period: VelocityPeriod; onPeriodChange: (patch: Partial<VelocityPeriod>) => void;
}) {
  const { preset, from, through } = period;
  const end = preset === "custom" ? (/^\d{4}-\d{2}-\d{2}$/.test(through) && through <= today ? shift(through, 1) : "") : shift(today, 1);
  const start = preset === "custom" ? from : shift(end, -Number(preset));
  const valid = !!start && !!end && start < end && (Date.parse(end) - Date.parse(start)) <= 366 * 86400000;
  const range = useMemo(() => ({ start_date: start, end_date: end, timezone: zone }), [start, end, zone]);
  const dates = useMemo(() => valid ? datesBetween(start, end) : [], [start, end, valid]);
  const rangeKey = JSON.stringify(range);
  const [base, setBase] = useState<{ key: string; data?: VelocityResponse; error?: string }>();
  const [selection, setSelection] = useState<string[]>();
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    if (!valid) return;
    const controller = new AbortController();
    void getPlayData<VelocityResponse>("stats/velocity", range, controller.signal, revision, retry).then((data) => {
      if (!controller.signal.aborted) setBase({ key: rangeKey, data });
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setBase({ key: rangeKey, error: error.message });
    });
    return () => controller.abort();
  }, [range, rangeKey, valid, revision, retry]);

  const baseResult = base?.key === rangeKey ? base : undefined;
  const choices = baseResult?.data?.artists;
  const names = selection ?? baseResult?.data?.series.map(({ artist }) => artist) ?? [];
  const requested = selection ? JSON.stringify([...new Set(selection.filter(Boolean))]) : "";
  const seriesKey = rangeKey + requested;
  const [result, setResult] = useState<{ key: string; data?: VelocityResponse; error?: string }>();
  useEffect(() => {
    if (!valid || !requested || requested === "[]") return;
    const controller = new AbortController();
    void getPlayData<VelocityResponse>("stats/velocity", { ...range, artists: requested }, controller.signal, revision, retry).then((data) => {
      if (!controller.signal.aborted) setResult({ key: seriesKey, data });
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setResult({ key: seriesKey, error: error.message });
    });
    return () => controller.abort();
  }, [range, seriesKey, valid, requested, revision, retry]);

  const seriesResult = result?.key === seriesKey ? result : undefined;
  const series = selection ? seriesResult?.data?.series : baseResult?.data?.series;
  const error = baseResult?.error || seriesResult?.error;
  const options = useMemo(() => [...new Set([...(choices ?? []), ...(selection ?? []).filter(Boolean)])]
    .map((name) => <option key={name}>{name}</option>), [choices, selection]);

  return <section className="velocity-studio">
    <div className="velocity-period">
      <label className="lab-field">Timeframe
        <select value={preset} onChange={(event) => {
          const next = event.target.value as VelocityPeriod["preset"];
          onPeriodChange(next === "custom" ? { preset: next, from: from || shift(today, -29), through: through || today } : { preset: next });
        }}>
          {Object.entries(velocityPresetsLabels).map(([value, name]) => <option key={value} value={value}>{name}</option>)}
        </select>
      </label>
      {preset === "custom" && <>
        <label className="lab-field">From<input type="date" max={today} value={from} onChange={(event) => onPeriodChange({ from: event.target.value })} /></label>
        <label className="lab-field">Through<input type="date" max={today} value={through} onChange={(event) => onPeriodChange({ through: event.target.value })} /></label>
      </>}
    </div>
    {!valid ? <p className="notice" role="status">Choose a period of 1–366 calendar days.</p> : error ?
      <p role="alert" className="notice">{error} <button className="text-link" onClick={() => {
        setBase(undefined);
        setResult(undefined);
        setRetry((value) => value + 1);
      }}>Retry</button></p> :
      !choices ? <p role="status" className="notice">Loading artist totals…</p> :
      !choices.length && !selection ? <EmptyState title="No imported plays in this period" /> : <>
        <div className="velocity-selectors">{[0, 1, 2].map(i => <label className="lab-field" key={i}>
          Artist {i + 1}
          <select value={names[i] ?? ""} onChange={event => {
            const next = [names[0] ?? "", names[1] ?? "", names[2] ?? ""];
            next[i] = event.target.value;
            setSelection(next);
          }}><option value="">None</option>{options}</select>
        </label>)}</div>
        <VelocityTrend key={rangeKey} dates={dates} series={series} hasSelection={requested !== "[]"} />
      </>}
  </section>;
}

function VelocityTrend({ dates, series, hasSelection }: {
  dates: string[]; series?: VelocityResponse["series"]; hasSelection: boolean;
}) {
  const [day, setDay] = useState<number>();
  const index = day ?? dates.length - 1;

  if (!hasSelection) return <EmptyState title="Choose an artist to see their plays" />;
  if (!series) return <p role="status" className="notice">Loading artist totals…</p>;
  return <>
    <div className="velocity-chart-frame lab-panel">
      <div className="canvas-toolbar"><span>Cumulative plays</span><output>{label(dates[index], true)}</output></div>
      <div className="velocity-readouts">{series.map(line => {
        const plays = line.values[index] ?? 0;
        return <div className="velocity-readout" key={line.artist}>
          <a href={artistURL(line.artist)}><i style={{ background: artistColor(line.artist) }}/>{line.artist}</a>
          <strong aria-label={playCount(plays)}>{fmt(plays)} <small>{plays === 1 ? "play" : "plays"}</small></strong>
        </div>;
      })}</div>
      <Chart series={series} dates={dates} index={index} />
      <div className="velocity-scrubber">
        <label htmlFor="velocity-day">Inspect day</label>
        <input id="velocity-day" type="range" min="0" max={dates.length - 1} value={index}
          aria-valuetext={label(dates[index], true)} onChange={event => setDay(Number(event.target.value))} />
      </div>
    </div>
    <p className="lab-footnote">Every credited artist receives a play, including collaborations.</p>
  </>;
}

const Chart = memo(function Chart({ series, dates, index }: {
  series: VelocityResponse["series"]; dates: string[]; index: number;
}) {
  const { max, x, y, paths } = useMemo(() => {
    const max = Math.max(1, ...series.map(({ values }) => values.at(-1) ?? 0));
    const x = (i: number) => 54 + i / Math.max(1, dates.length - 1) * 886;
    const y = (n: number) => 250 - n / max * 210;
    const paths = series.map(({ values }) => values.map((value, i) => x(i) + "," + y(value)).join(" "));
    return { max, x, y, paths };
  }, [series, dates.length]);
  const ticks = [...new Set([0, Math.floor(max / 2), max])];
  return <div className="velocity-plot" role="img" aria-label="Cumulative artist plays">
    <div className="velocity-ticks" aria-hidden="true" style={{ "--tick-width": `${fmt(max).length + 1}ch` } as CSSProperties}>
      {ticks.map(value => <span key={value} style={{ top: (y(value) - 40) / 210 * 100 + "%" }}>{fmt(value)}</span>)}
    </div>
    <svg className="velocity-visual" viewBox="54 40 886 210" preserveAspectRatio="none" aria-hidden="true">
      {ticks.map(value => <line key={value} className="lab-grid-line" x1="54" x2="940" y1={y(value)} y2={y(value)} />)}
      {series.map((line, i) => <g key={line.artist} stroke={artistColor(line.artist)}>
        <polyline fill="none" strokeWidth="3" vectorEffect="non-scaling-stroke" points={paths[i]} />
        <line x1={x(index)} x2={x(index)} y1={y(line.values[index] ?? 0)} y2={y(line.values[index] ?? 0)}
          strokeWidth="9" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
      </g>)}
      <line className="velocity-guide" x1={x(index)} x2={x(index)} y1="40" y2="250" />
    </svg>
    <div className="velocity-dates" aria-hidden="true">
      <span>{label(dates[0])}</span>{dates.length > 1 && <span>{label(dates.at(-1)!)}</span>}
    </div>
  </div>;
});
