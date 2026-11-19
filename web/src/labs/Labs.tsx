import { useContext, useEffect, useMemo, useRef, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { Activity, Listen } from "../api/client";
import { artists, label, localDay, shift } from "../model";
import { albums, albumURL, artistURL, datesBetween, observedStreak, palette, colors, contrast, mix } from "./model";
import type { Album, LabColors } from "./model";
import { fmt } from "../components/Listening";
import { StudioMode } from "../components/Preferences";
import { Icon } from "../components/Shell";
import type { IconName } from "../components/Shell";
import { ExperimentPreview, previewData } from "./ExperimentPreview";
import { FlameGallery, StreakFlame, flameStageFor, streakDays } from "./StreakFlame";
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
    artistArt: (name: string, large?: boolean) => ReactNode;
    artistCredit: (name: string) => ReactNode;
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
    {props.error ? props.error : experiment === "atlas" ? props.artistMap : experiment === "velocity" ? props.velocity : !loaded ? <p role="status" className="scope-note">Loading imported history for this experiment…</p> : experiment === "quilt" ? <Quilt {...props}/> : experiment === "activity" ? <ActivityHistory {...props}/> : experiment === "pixels" ? <PixelGrid {...props}/> : experiment === "bubbles" ? props.bubbles : props.wall}
  </>;
}
const previewIcons: Record<string, IconName> = {
    activity: "history", velocity: "overview", pixels: "calendar", bubbles: "artists", wall: "artists", atlas: "atlas",
};

function LabGallery({ rows, zone, loaded, range, art, artistArt, artistCredit }: Props) {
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
        <section className="lab-featured">
            <div className="lab-feature-copy">
                <h2>Album quilt</h2>
                <p>Create and download an album grid.</p>
                <a className="lab-primary" href="#labs/quilt">Open quilt editor</a>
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
        {loaded && !rows.length && <p className="lab-gallery-empty">No imported plays in this period.</p>}
        <section className="experiment-gallery" aria-label="More listening experiments">
            {Object.entries(labDefinitions).filter(([key]) => key !== "quilt").map(([key, lab]) => (
                <div className="experiment-entry" key={key}>
                    <a href={"#labs/" + key} className="experiment-link">
                        <div className="experiment-preview" data-experiment={key} aria-hidden="true">
                            {previews ? <ExperimentPreview experiment={key} data={previews} artistArt={artistArt} />
                                : <span className="experiment-empty-icon"><Icon name={previewIcons[key]} /></span>}
                        </div>
                        <div className="experiment-caption">
                            <div><h2>{lab.name}</h2><p>{lab.description}</p></div><Icon name="right" />
                        </div>
                    </a>
                    {key === "wall" && previews && <div className="experiment-credits">
                        {previews.ranked.slice(0, 3).map(({ name }) => <div key={name}>{artistCredit(name)}</div>)}
                    </div>}
                </div>
            ))}
        </section>
    </>;
}
function Quilt({ rows, range, art, onAlbumSelection }: Props) {
    const studio = useContext(StudioMode);
    const [title, setTitle] = useState("On repeat"), [layout, setLayout] = useState("3x2"), [labels, setLabels] = useState(true), [order, setOrder] = useState("plays"), [gap, setGap] = useState(12), [background, setBackground] = useState("#ffffff"), [status, setStatus] = useState(""), [busy, setBusy] = useState(false);
    const preview = useRef<HTMLDivElement>(null), [columns, count] = layout.split("x").map(Number);
    const list = albums(rows);
    if (order === "recent")
        list.sort((a, b) => b.rows.map(r => r.played_at).sort().at(-1)!.localeCompare(a.rows.map(r => r.played_at).sort().at(-1)!));
    const selected = list.slice(0, columns * count), ink = contrast(background, "#252b3b") > 4.5 ? "#252b3b" : "#ffffff";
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
            const size = 400, spacing = gap * 2, padding = 48;
            const cellHeight = studio ? 96 : size + (labels ? 76 : 0);
            const canvas = document.createElement("canvas");
            canvas.width = columns * size + (columns - 1) * spacing + padding * 2;
            canvas.height = Math.ceil(selected.length / columns) * cellHeight + (Math.ceil(selected.length / columns) - 1) * spacing + 280;
            const ctx = canvas.getContext("2d");
            if (!ctx)
                throw new Error("Your browser could not create the image.");
            ctx.fillStyle = background;
            ctx.fillRect(0, 0, canvas.width, canvas.height);
            ctx.fillStyle = ink;
            ctx.font = "48px Arial";
            ctx.fillText(title || "On repeat", padding, 90, canvas.width - padding * 2);
            ctx.font = "22px Arial";
            ctx.fillText(`${label(range.start_date, true)} – ${label(shift(range.end_date, -1), true)}`, padding, 130);
            const cells = [...host.querySelectorAll(".quilt-record")];
            for (let i = 0; i < selected.length; i++) {
                const x = padding + i % columns * (size + spacing);
                const y = 180 + Math.floor(i / columns) * (cellHeight + spacing);
                const image = cells[i]?.querySelector("img");
                if (image) {
                    await image.decode();
                    const crop = Math.min(image.naturalWidth, image.naturalHeight);
                    ctx.drawImage(image, (image.naturalWidth - crop) / 2, (image.naturalHeight - crop) / 2,
                        crop, crop, x, y, size, size);
                }
                else if (!studio) {
                    ctx.fillStyle = ink;
                    ctx.globalAlpha = .08;
                    ctx.fillRect(x, y, size, size);
                    ctx.globalAlpha = 1;
                    ctx.font = "24px Arial";
                    ctx.fillText("Artwork unavailable", x + 20, y + size / 2, size - 40);
                }
                if (showLabels) {
                    const labelTop = studio ? y : y + size;
                    ctx.fillStyle = ink;
                    ctx.font = "bold 24px Arial";
                    ctx.fillText(selected[i].title, x, labelTop + 31, size);
                    ctx.font = "21px Arial";
                    ctx.fillText(selected[i].credits.join(" · "), x, labelTop + 59, size);
                }
            }
            ctx.fillStyle = ink;
            ctx.font = "20px Arial";
            ctx.fillText("Viewer", padding, canvas.height - 40);
            const blob = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, "image/png"));
            if (!blob)
                throw new Error("The image could not be created.");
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
    if (!selected.length) return <p className="lab-empty">There are no imported albums in this period. Choose another timeframe.</p>;
    return <div className="quilt-editor">
        <form className="quilt-control-panel" onSubmit={e => e.preventDefault()}>
            <h2>Quilt settings</h2>
            <label className="lab-field">Title<input value={title} maxLength={50} onChange={e => setTitle(e.target.value)} /></label>
            <fieldset className="quilt-layout-picker">
                <legend>Layout</legend>
                {["2x2", "3x2", "2x3"].map(value => <button type="button" key={value} aria-pressed={layout === value}
                    onClick={() => setLayout(value)}>{value.replace("x", " × ")}</button>)}
            </fieldset>
            <label className="lab-field">Albums<select value={order} onChange={e => setOrder(e.target.value)}>
                <option value="plays">Most played</option><option value="recent">Most recent</option>
            </select></label>
            <label className="lab-field">Spacing<input type="range" min="0" max="24" value={gap} onChange={e => setGap(Number(e.target.value))} /></label>
            <label className="lab-field">Paper<input type="color" value={background} onChange={e => setBackground(e.target.value)} /></label>
            {!studio && <label className="lab-checkbox"><input type="checkbox" checked={labels}
                onChange={e => setLabels(e.target.checked)} />Show album names</label>}
            <div className="quilt-download">
                <button className="lab-primary" type="button" disabled={busy} onClick={() => void download()}>{busy ? "Preparing…" : "Download PNG"}</button>
                <p role="status">{status}</p>
            </div>
        </form>
        <section className="quilt-workspace" aria-label="Quilt preview">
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
        months.set(Math.floor((i + offset) / 7) + 1, new Date(d.date + "T12:00:00Z").toLocaleDateString("en-GB", { month: "short", timeZone: "UTC" })); });
    useEffect(() => { if (scroller.current)
        scroller.current.scrollLeft = scroller.current.scrollWidth; setSelected(""); setHovered(""); setFocusIndex(-1); }, [activity]);
    const description = (d: typeof days[number]) => `${label(d.date, true)}: ${d.plays === null ? "history not scanned" : d.plays + " observed plays"}${d.scan_status === "partial" ? ", partially scanned" : ""}`;
    return <section className="activity-studio" aria-label="Listening activity history">
      <div className="activity-controls">
        <label>Show<select aria-label="Activity range" value={activityMonths} onChange={e => onActivityMonths(Number(e.target.value))}>
          {[12, 6, 3].map(n => <option key={n} value={n}>Last {n} months</option>)}
        </select></label>
        {activity && <span>{label(activity.range.start_date, true)} – {label(days.at(-1)?.date ?? activity.range.end_date, true)}</span>}
      </div>
      {!activity ? <p role="status">Loading activity history…</p> : <>
        <div className="activity-summary">
          <div className="activity-stat">
            <span className="activity-stat-icon activity-violet"><Icon name="history" /></span>
            <dl><dt>Tracked plays</dt><dd>{fmt(total)}</dd></dl>
          </div>
          <div className="activity-stat">
            <span className="activity-stat-icon activity-green"><Icon name="calendar" /></span>
            <dl><dt>Most active day</dt><dd>{total ? weekday : "No plays yet"}
              <small>{total ? Math.round(best / total * 100) : 0}% of plays</small>
            </dd></dl>
          </div>
          <div className="activity-stat activity-streak-stat" role="group" aria-label="Current streak">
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
        <section className="activity-panel"><h2>Activity history</h2><div ref={scroller} className="activity-chart-scroll" tabIndex={0} role="group" aria-label="Scrollable listening calendar"><div className="activity-calendar" style={{ "--activity-weeks": Math.ceil((days.length + offset) / 7) } as CSSProperties}><div className="activity-months" aria-hidden="true">{[...months].map(([col, month]) => <span key={col} style={{ gridColumn: col }}>{month}</span>)}</div><div className="activity-weekdays" aria-hidden="true">{["Mon", "", "Wed", "", "Fri", "", "Sun"].map((d, i) => <span key={i}>{d}</span>)}</div><div className="activity-days" role="group" aria-label="Daily plays" onPointerLeave={() => setHovered("")}>{Array.from({ length: offset }, (_, i) => <span key={"blank" + i}/>)}{days.map((d, i) => <button type="button" key={d.date} className={"activity-day " + (d.plays === null ? "activity-unknown" : "")} data-level={d.plays ? Math.ceil(d.plays / max * 4) : 0} title={description(d)} aria-label={description(d)} tabIndex={i === (focusIndex < 0 ? days.length - 1 : focusIndex) ? 0 : -1} onFocus={() => { setSelected(d.date); setFocusIndex(i); }} onPointerEnter={() => setHovered(d.date)} onClick={() => onDay(d.date)} onKeyDown={e => { const steps: Record<string, number> = { ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7 }; const index = e.key === "Home" ? 0 : e.key === "End" ? days.length - 1 : Object.hasOwn(steps, e.key) ? Math.min(days.length - 1, Math.max(0, i + steps[e.key])) : undefined; if (index !== undefined) {
        e.preventDefault();
        scroller.current?.querySelectorAll<HTMLButtonElement>(".activity-day")[index]?.focus();
    } }}/>)}</div></div></div><div className="activity-legend"><span>Less</span>{[0, 1, 2, 3, 4].map(n => <i key={n} data-level={n}/>)}<span>More</span><i className="activity-unknown"/><span>Unscanned</span></div><p className="activity-inspection" aria-live="polite">{inspected && description(inspected)}</p><form className="activity-day-picker" onSubmit={e => {
        e.preventDefault();
        const input = e.currentTarget.elements.namedItem("day") as HTMLInputElement;
        const chosen = days.find(day => day.date === input.value);
        if (chosen) onDay(chosen.date);
    }}><label>Choose a day<input name="day" type="date" required min={days[0]?.date} max={days.at(-1)?.date} value={active?.date ?? ""} onChange={e => setSelected(e.target.value)}/></label><button className="lab-secondary" disabled={!active}>View day</button></form></section><p className="lab-footnote">Streaks use observed plays within the selected range. Unscanned days have unknown history and break the observed streak. An unfinished final day retains yesterday’s streak.</p></>}</section>;
}
function PixelGrid({ rows, activity, zone, onDay, range, prefs, month, onMonthChange }: Props) {
    const [mode, setMode] = useState("volume"), ranked = artists(rows), start = range.start_date, dates = datesBetween(start, range.end_date), offset = (new Date(start + "T12:00:00Z").getUTCDay() + 6) % 7;
    const counts = dates.map(date => rows.filter(r => localDay(r.played_at, zone) === date)), max = Math.max(1, ...counts.map(r => r.length));
    return <><div className="month-tools"><label className="lab-field">Month<input type="month" aria-label="Listening grid month" value={month} min="0001-01" max="9999-11" onChange={event => { if (/^\d{4}-\d{2}$/.test(event.target.value) && event.target.validity.valid)
        onMonthChange(event.target.value); }}/></label><div className="lab-segmented" role="group" aria-label="Grid colors">{["volume", "artists"].map(value => <button key={value} aria-pressed={mode === value} onClick={() => setMode(value)}>{value === "volume" ? "Play count" : "Top artist"}</button>)}</div></div><div className="listening-month"><div className="listening-weekdays" aria-hidden="true">{["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map(name => <span key={name}>{name}</span>)}</div><div className="listening-pixels">{Array.from({ length: offset }, (_, i) => <span key={"blank" + i}/>)}{dates.map((date, i) => { const items = counts[i], person = artists(items)[0], status = activity?.days.find(d => d.date === date), fill = mode === "artists" && person ? palette[Math.max(0, ranked.findIndex(a => a.name === person.name)) % palette.length] : items.length ? mix(colors(prefs).accent, colors(prefs).bg, .25 + items.length / max * .65) : mix(colors(prefs).bg, colors(prefs).ink, .97); return <button className="listening-day" key={date} style={{ "--day-fill": fill, "--day-ink": contrast(fill, "#000000") >= contrast(fill, "#ffffff") ? "#000000" : "#ffffff" } as CSSProperties} onClick={() => onDay(date)} aria-label={`${label(date, true)}, ${status?.plays === null ? "unscanned" : items.length + " plays"}${person ? ", " + person.name : ""}`}><span>{Number(date.slice(-2))}</span><small>{status?.plays === null ? "?" : items.length}</small></button>; })}</div><p className="lab-footnote">Select a day for its artists, tracks and listening history. A question mark means history has not been scanned.</p></div></>;
}
