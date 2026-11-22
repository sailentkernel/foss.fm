import { useContext, useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { Activity, Listen } from "../api/client";
import { artistColor, artists, calendarLabel, coverageLabels, label, localDay, playCount, shift } from "../model";
import { albums, albumURL, artistURL, datesBetween, observedStreak, contrast, mix } from "./model";
import type { Album, LabColors } from "./model";
import { CoverageKey, EmptyState, fmt } from "../components/Listening";
import { StudioMode } from "../components/Preferences";
import { Icon } from "../components/Shell";
import type { IconName } from "../components/Shell";
import { ExperimentPreview, previewData } from "./ExperimentPreview";
import { FlameGallery, StreakFlame, flameStageFor, streakDays } from "./StreakFlame";
import { exportQuilt } from "./quilt-export";
import "./labs.css";
export const labDefinitions: Record<string, {
    name: string;
    description: string;
}> = {
    activity: { name: "Activity history", description: "See your listening habits, one day at a time." },
    quilt: { name: "Album quilt", description: "Arrange album covers and export a PNG." },
    velocity: { name: "Artist velocity", description: "Compare cumulative artist plays." },
    pixels: { name: "Listening grid", description: "Daily plays and artist breakdowns." },
    bubbles: { name: "Artist bubbles", description: "Compare artists by share of plays or listening time." },
    wall: { name: "Artist wall", description: "Rank artists and choose how their artwork is displayed." },
    atlas: { name: "Artist map", description: "Explore genre clusters and shared artist credits." },
};
type Props = {
    experiment: string;
    rows: Listen[];
    loaded: boolean;
    range: {
        start_date: string;
        end_date: string;
    };
    zone: string;
    activity: Activity | null;
    activityMonths: number;
    onActivityMonths: (value: number) => void;
    onDay: (day: string) => void;
    art: (album: Album, large?: boolean) => ReactNode;
    wallPreview: ReactNode;
    wallPreviewCredits: ReactNode;
    velocityPreviewRange: string;
    prefs: LabColors;
    artistMap: ReactNode;
    bubbles: ReactNode;
    wall: ReactNode;
    velocity: ReactNode;
    month: string;
    onMonthChange: (month: string) => void;
    onAlbumSelection: (ids: string[]) => void;
    error?: ReactNode;
};
export function Labs(props: Props) {
    const { experiment, loaded } = props;
    if (!experiment) return <LabGallery {...props} />;
    return <><div className="lab-toolbar"><a className="lab-back" href="#labs"><Icon name="left"/>All Labs</a><label className="lab-jump"><span className="screen-reader">Choose an experiment</span><select aria-label="Choose an experiment" value={experiment} onChange={e => { location.hash = "labs/" + e.target.value; }}>{Object.entries(labDefinitions).map(([key, lab]) => <option key={key} value={key}>{lab.name}</option>)}</select></label></div>
    {props.error ? props.error : experiment === "atlas" ? props.artistMap : experiment === "velocity" ? props.velocity : !loaded ? <p role="status" className="notice">Loading imported history for this experiment…</p> : experiment === "quilt" ? <Quilt {...props}/> : experiment === "activity" ? <ActivityHistory {...props}/> : experiment === "pixels" ? <PixelGrid {...props}/> : experiment === "bubbles" ? props.bubbles : props.wall}
  </>;
}
const previewIcons: Record<string, IconName> = {
    activity: "history", velocity: "overview", pixels: "calendar", bubbles: "artists", wall: "artists", atlas: "atlas",
};

function LabGallery({ rows, zone, loaded, range, art, wallPreview, wallPreviewCredits, velocityPreviewRange, month }: Props) {
    const studio = useContext(StudioMode);
    const records = useMemo(() => studio ? [] : albums(rows).slice(0, 6), [studio, rows]);
    const previews = useMemo(() => studio ? null : previewData(rows, zone), [studio, rows, zone]);
    if (studio) {
        const descriptions: Record<string, string> = {
            quilt: "Arrange album titles and export a PNG.",
            wall: "Rank artists by plays, listening time or recency.",
        };
        return <section className="studio-experiments" aria-label="Listening experiments">
            {Object.entries(labDefinitions).map(([key, lab]) => <a key={key} href={"#labs/" + key}>
                <h2>{lab.name}</h2><p>{descriptions[key] ?? lab.description}</p>
            </a>)}
        </section>;
    }
    return <>
        <section className="lab-featured lab-panel">
            <div className="lab-feature-copy">
                <h2>Album quilt</h2>
                <p>Create and download an album grid.</p>
                <a className="settings-button primary" href="#labs/quilt">Open quilt editor</a>
            </div>
            <a className="lab-feature-art" href="#labs/quilt" aria-label="Open album quilt editor">
                <div className="featured-poster" aria-hidden="true">
                    <div className="featured-poster-heading"><span>On repeat</span>
                        {records.length > 0 && <small>{label(range.start_date)} – {label(shift(range.end_date, -1))}</small>}
                    </div>
                    <div className="featured-poster-covers">
                        {records.map(record => <span key={record.key}>{art(record)}</span>)}
                        {Array.from({ length: 6 - records.length }, (_, index) => <span key={index} />)}
                    </div>
                    <span className="featured-poster-footer">Viewer</span>
                </div>
            </a>
        </section>
        {loaded && !rows.length && <EmptyState title="No imported plays in this period" />}
        <section className="experiment-gallery" aria-label="More listening experiments">
            {Object.entries(labDefinitions).filter(([key]) => key !== "quilt").map(([key, lab]) => (
                <div className="experiment-entry" key={key}>
                    <a href={"#labs/" + key} className="experiment-link">
                        <div className="experiment-preview lab-panel" data-experiment={key} aria-hidden="true">
                            {previews ? key === "wall" ? wallPreview : <ExperimentPreview experiment={key} data={previews} />
                                : <span className="experiment-empty-icon"><Icon name={previewIcons[key]} /></span>}
                        </div>
                        <div className="experiment-caption">
                            <div>
                                <h2>{lab.name}</h2><p>{lab.description}</p>
                                {previews && key === "pixels" && previews.last.slice(0, 7) !== month && <p>
                                    Preview from {calendarLabel(previews.last, { month: "long", year: "numeric" })}. Opens in {calendarLabel(month + "-01", { month: "long", year: "numeric" })}.
                                </p>}
                                {previews && key === "velocity" && <p>
                                    Preview from {label(previews.velocityStart)} to {label(previews.last, true)}. Opens with {velocityPreviewRange}.
                                </p>}
                            </div>
                            <Icon name="right" />
                        </div>
                    </a>
                    {key === "wall" && previews && wallPreviewCredits}
                </div>
            ))}
        </section>
    </>;
}
function Quilt({ rows, range, art, prefs, onAlbumSelection }: Props) {
    const studio = useContext(StudioMode);
    const [title, setTitle] = useState("On repeat"), [layout, setLayout] = useState("3x2"), [labels, setLabels] = useState(true), [order, setOrder] = useState("plays"), [gap, setGap] = useState(12), [paper, setPaper] = useState(""), [status, setStatus] = useState(""), [busy, setBusy] = useState(false);
    const preview = useRef<HTMLDivElement>(null), [columns, count] = layout.split("x").map(Number);
    const list = albums(rows);
    if (order === "recent")
        list.sort((a, b) => b.rows.map(r => r.played_at).sort().at(-1)!.localeCompare(a.rows.map(r => r.played_at).sort().at(-1)!));
    const selected = list.slice(0, columns * count);
    const background = paper || prefs.bg;
    const ink = contrast(background, prefs.ink) >= 4.5 ? prefs.ink : contrast(background, "#000000") >= 4.5 ? "#000000" : "#ffffff";
    const showLabels = studio || labels;
    const selection = JSON.stringify(studio ? [] : selected.map(album => album.reference));
    useEffect(() => { onAlbumSelection(JSON.parse(selection)); }, [selection, onAlbumSelection]);
    async function download() {
        setBusy(true);
        setStatus("Preparing image…");
        try {
            const host = preview.current;
            if (!host)
                return;
            const blob = await exportQuilt(host);
            if (!host.isConnected)
                return;
            const url = URL.createObjectURL(blob), link = document.createElement("a");
            link.href = url;
            link.download = "album-quilt.png";
            link.click();
            setTimeout(() => URL.revokeObjectURL(url), 10000);
            setStatus("PNG ready. Check your downloads.");
        }
        catch (e) {
            setStatus((e as Error).message + " Try again.");
        }
        finally {
            setBusy(false);
        }
    }
    if (!selected.length) return <EmptyState title="No imported albums in this period"><p>Choose another timeframe.</p></EmptyState>;
    return <div className="quilt-editor">
        <form className="quilt-control-panel" onSubmit={e => e.preventDefault()}>
            <h2>Quilt settings</h2>
            <label className="lab-field">Title<input value={title} maxLength={50} onChange={e => setTitle(e.target.value)} /></label>
            <fieldset className="quilt-layout-picker lab-segmented">
                <legend>Layout</legend>
                {["2x2", "3x2", "2x3"].map(value => <button type="button" key={value} aria-pressed={layout === value}
                    onClick={() => setLayout(value)}>{value.replace("x", " × ")}</button>)}
            </fieldset>
            <label className="lab-field">Albums<select value={order} onChange={e => setOrder(e.target.value)}>
                <option value="plays">Most played</option><option value="recent">Most recent</option>
            </select></label>
            <label className="lab-field">Spacing<input type="range" min="0" max="24" value={gap} onChange={e => setGap(Number(e.target.value))} /></label>
            <label className="lab-field">Paper<input type="color" value={background} onChange={e => setPaper(e.target.value)} /></label>
            {!studio && <label className="lab-checkbox"><input type="checkbox" checked={labels}
                onChange={e => setLabels(e.target.checked)} />Show album names</label>}
            <div className="quilt-download">
                <button className="settings-button primary" type="button" disabled={busy} onClick={() => void download()}>{busy ? "Preparing…" : "Download PNG"}</button>
                <p role="status">{status}</p>
            </div>
        </form>
        <section className="quilt-workspace lab-panel" aria-label="Quilt preview">
            <div className="canvas-toolbar"><span>Print preview</span><span>{selected.length} albums</span></div>
            <div className="quilt-stage">
                <div ref={preview} className="quilt-poster" style={{ background, color: ink, "--poster-gap": gap + "px" } as CSSProperties}>
                    <header className="quilt-poster-heading"><h2>{title || "On repeat"}</h2><p>{label(range.start_date)} – {label(shift(range.end_date, -1))}</p></header>
                    <div className="quilt-records" style={{ "--quilt-columns": columns } as CSSProperties}>
                        {selected.map(record => <a className="quilt-record" key={record.key} href={albumURL(record)}>
                            {!studio && art(record)}
                            {showLabels && <span><strong>{record.title}</strong><small>{record.credits.join(" · ")}</small></span>}
                        </a>)}
                    </div>
                    <footer className="quilt-poster-footer"><span>Viewer</span><span>{selected.length} albums</span></footer>
                </div>
            </div>
        </section>
    </div>;
}
function ActivityHistory({ activity, activityMonths, onActivityMonths, onDay }: Props) {
    const studio = useContext(StudioMode);
    const scroller = useRef<HTMLDivElement>(null), [selected, setSelected] = useState(""), [hovered, setHovered] = useState(""), [focusIndex, setFocusIndex] = useState(-1);
    const [flamePaused, setFlamePaused] = useState(false);
    const days = activity?.days ?? [], offset = days.length ? (new Date(days[0].date + "T12:00:00Z").getUTCDay() + 6) % 7 : 0;
    const max = Math.max(1, ...days.map(d => d.plays ?? 0)), weekdayCounts = Array<number>(7).fill(0), total = days.reduce((n, d) => n + (d.plays ?? 0), 0), streak = observedStreak(days);
    const flame = flameStageFor(streak.current);
    days.forEach(d => { weekdayCounts[(new Date(d.date + "T12:00:00Z").getUTCDay() + 6) % 7] += d.plays ?? 0; });
    const best = Math.max(...weekdayCounts), weekday = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"][weekdayCounts.indexOf(best)];
    const active = days.find(d => d.date === selected) ?? days.at(-1), inspected = days.find(d => d.date === hovered) ?? active, months = new Map<number, string>();
    days.forEach((d, i) => { if (i === 0 || d.date.endsWith("-01"))
        months.set(Math.floor((i + offset) / 7) + 1, calendarLabel(d.date, { month: "short" })); });
    useEffect(() => { if (scroller.current)
        scroller.current.scrollLeft = scroller.current.scrollWidth; setSelected(""); setHovered(""); setFocusIndex(-1); }, [activity]);
    const description = (d: typeof days[number]) => [label(d.date, true),
        d.plays === null ? coverageLabels.unscanned : playCount(d.plays),
        d.scan_status === "partial" ? coverageLabels.partial : null].filter(Boolean).join(" · ");
    return <section className="activity-studio" aria-label="Listening activity history">
      <div className="activity-controls">
        <label className="lab-field">Show<select aria-label="Activity range" value={activityMonths} onChange={e => onActivityMonths(Number(e.target.value))}>
          {[12, 6, 3].map(n => <option key={n} value={n}>Last {n} months</option>)}
        </select></label>
        {activity && <span>{label(activity.range.start_date, true)} – {label(days.at(-1)?.date ?? activity.range.end_date, true)}</span>}
      </div>
      {!activity ? <p role="status" className="notice">Loading activity history…</p> : <>
        <div className="activity-summary">
          <div className="activity-stat lab-panel">
            <span className="activity-stat-icon"><Icon name="history" /></span>
            <dl><dt>Tracked plays</dt><dd>{fmt(total)}</dd></dl>
          </div>
          <div className="activity-stat lab-panel">
            <span className="activity-stat-icon"><Icon name="calendar" /></span>
            <dl><dt>Most active day</dt><dd>{total ? weekday : "No plays yet"}
              <small>{total ? Math.round(best / total * 100) : 0}% of plays</small>
            </dd></dl>
          </div>
          <div className="activity-stat activity-streak-stat lab-panel" role="group" aria-label="Current streak">
            {!studio && <StreakFlame stage={flame} motion="loop" paused={flamePaused} />}
            <dl><dt>Current streak</dt><dd>{streakDays(streak.current)}
              <small>{!studio && flame.name + " · "}Longest: {streakDays(streak.longest)}</small>
            </dd></dl>
          </div>
        </div>
        {!studio && <div className="streak-flame-options">
          <FlameGallery current={flame} />
          {streak.current > 0 && <button className="streak-flame-motion" type="button" onClick={() => setFlamePaused(value => !value)}>
            {flamePaused ? "Resume flame animation" : "Pause flame animation"}
          </button>}
        </div>}
        <section className="activity-panel lab-panel">
          <h2>Daily plays</h2>
          <div ref={scroller} className="activity-chart-scroll" tabIndex={0} role="group" aria-label="Scrollable listening calendar">
            <div className="activity-calendar" style={{ "--activity-weeks": Math.ceil((days.length + offset) / 7) } as CSSProperties}>
              <div className="activity-months" aria-hidden="true">{[...months].map(([col, month]) =>
                <span key={col} style={{ gridColumn: col }}>{month}</span>)}</div>
              <div className="activity-weekdays" aria-hidden="true">{["Mon", "", "Wed", "", "Fri", "", "Sun"].map((d, i) =>
                <span key={i}>{d}</span>)}</div>
              <div className="activity-days" role="group" aria-label="Daily plays" onPointerLeave={() => setHovered("")}>
                {Array.from({ length: offset }, (_, i) => <span key={"blank" + i} />)}
                {days.map((d, i) => <button type="button" key={d.date} className="activity-day"
                  data-coverage={d.scan_status} data-level={d.plays ? Math.ceil(d.plays / max * 4) : 0}
                  aria-disabled={d.scan_status === "unscanned" || undefined} title={description(d)} aria-label={description(d)}
                  tabIndex={i === (focusIndex < 0 ? days.length - 1 : focusIndex) ? 0 : -1}
                  onFocus={() => { setSelected(d.date); setFocusIndex(i); }}
                  onPointerEnter={() => setHovered(d.date)}
                  onClick={() => { if (d.scan_status !== "unscanned") onDay(d.date); }}
                  onKeyDown={event => {
                    const steps: Record<string, number> = { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 };
                    const index = event.key === "Home" ? 0 : event.key === "End" ? days.length - 1
                      : Object.hasOwn(steps, event.key) ? Math.min(days.length - 1, Math.max(0, i + steps[event.key])) : undefined;
                    if (index !== undefined) {
                      event.preventDefault();
                      scroller.current?.querySelectorAll<HTMLButtonElement>(".activity-day")[index]?.focus();
                    }
                  }} />)}
              </div>
            </div>
          </div>
          <div className="activity-legend">
            <span>Less</span>{[0, 1, 2, 3, 4].map(level => <i key={level} data-level={level} />)}<span>More</span>
            <CoverageKey days={days} />
          </div>
          <p className="activity-inspection" aria-live="polite">{inspected && description(inspected)}</p>
          <form className="activity-day-picker" onSubmit={event => {
              event.preventDefault();
              const input = event.currentTarget.elements.namedItem("day") as HTMLInputElement;
              const chosen = days.find(day => day.date === input.value);
              if (chosen && chosen.scan_status !== "unscanned") onDay(chosen.date);
            }}>
            <label className="lab-field">Choose a day<input name="day" type="date" required min={days[0]?.date}
              max={days.at(-1)?.date} value={active?.date ?? ""} onChange={event => setSelected(event.target.value)} /></label>
            <button className="settings-button primary" disabled={!active || active.scan_status === "unscanned"}>View day</button>
          </form>
        </section>
        <p className="lab-footnote">Streaks use observed plays within the selected range. Unscanned days have unknown history and break the observed streak. An unfinished final day retains yesterday’s streak.</p>
      </>}
    </section>;
}
function PixelGrid({ rows, activity, zone, onDay, range, prefs, month, onMonthChange }: Props) {
    const [mode, setMode] = useState("volume");
    const start = range.start_date;
    const dates = datesBetween(start, range.end_date);
    const offset = (new Date(start + "T12:00:00Z").getUTCDay() + 6) % 7;
    const byDay = new Map<string, Listen[]>();
    for (const row of rows) {
      const day = localDay(row.played_at, zone);
      const items = byDay.get(day) ?? [];
      items.push(row);
      byDay.set(day, items);
    }
    const coverage = new Map(activity?.days.map(day => [day.date, day.scan_status]));
    const max = Math.max(1, ...Array.from(byDay.values(), items => items.length));

    return <>
      <div className="month-tools">
        <label className="lab-field">Month<input type="month" aria-label="Listening grid month" value={month} min="0001-01" max="9999-11"
          onChange={event => {
            if (/^\d{4}-\d{2}$/.test(event.target.value) && event.target.validity.valid) onMonthChange(event.target.value);
          }} /></label>
        <div className="lab-segmented" role="group" aria-label="Grid colors">
          <button aria-pressed={mode === "volume"} onClick={() => setMode("volume")}>Play count</button>
          <button aria-pressed={mode === "artists"} onClick={() => setMode("artists")}>Top artist</button>
        </div>
      </div>
      <div className="listening-month lab-panel">
        <div className="listening-weekdays" aria-hidden="true">
          {["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map(name => <span key={name}>{name}</span>)}
        </div>
        <div className="listening-pixels">
          {Array.from({ length: offset }, (_, index) => <span key={"blank" + index} />)}
          {dates.map(date => {
            const items = byDay.get(date) ?? [];
            const person = artists(items)[0];
            const status = coverage.get(date) ?? "unscanned";
            const fill = mode === "artists" && person ? artistColor(person.name)
              : items.length ? mix(prefs.accent, prefs.bg, .38 + items.length / max * .62) : mix(prefs.bg, prefs.ink, .92);
            const ink = contrast(fill, "#000000") >= 4.5 ? "#000000" : "#ffffff";
            const description = [label(date, true), status === "unscanned" ? coverageLabels.unscanned : playCount(items.length),
              status === "partial" ? coverageLabels.partial : null, person?.name].filter(Boolean).join(" · ");
            return <button className="listening-day" key={date} data-coverage={status} disabled={status === "unscanned"}
              style={{ "--day-fill": fill, "--day-ink": ink } as CSSProperties} onClick={() => onDay(date)}
              title={description} aria-label={description}>
              <span>{Number(date.slice(-2))}</span>{status !== "unscanned" && <small>{items.length}</small>}
            </button>;
          })}
        </div>
        <CoverageKey days={dates.map(date => ({ scan_status: coverage.get(date) ?? "unscanned" }))} />
      </div>
      <p className="lab-footnote">Select a day for its artists, tracks and listening history.</p>
    </>;
}
