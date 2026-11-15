import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { get, allListens } from "./api/client";
import type {
  Activity,
  Comparison,
  Filters,
  History,
  Listen,
  Overview,
  Rankings,
  SyncStatus,
} from "./api/client";
import {
  artists,
  connections,
  duration,
  label,
  localDay,
  segments,
  shift,
  topAlbum,
  recordedTime,
} from "./model";
function stored(key: string, fallback: string) {
  try {
    return localStorage.getItem(key) || fallback;
  } catch {
    return fallback;
  }
}
function keep(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    /* Private browsing can disallow storage. */
  }
}
const fmt = (n: number) => n.toLocaleString();
function Sleeve({ title, large = false }: { title: string; large?: boolean }) {
  return (
    <span
      className={"sleeve-fallback " + (large ? "large" : "")}
      role="img"
      aria-label={"Artwork unavailable for " + title}
    >
      <b>
        {title
          .split(/\s+/)
          .slice(0, 2)
          .map((s) => s[0])
          .join("")}
      </b>
      <small>Artwork unavailable</small>
    </span>
  );
}
function Dialog({
  title,
  children,
  onClose,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const prior = document.activeElement as HTMLElement;
    ref.current?.showModal();
    return () => prior?.focus();
  }, []);
  return (
    <dialog ref={ref} onCancel={onClose} aria-labelledby="detail-title">
      <button
        className="dialog-close"
        onClick={onClose}
        aria-label="Close detail"
      >
        ×
      </button>
      <div className="dialog-content">
        <h2 id="detail-title">{title}</h2>
        {children}
      </div>
    </dialog>
  );
}
function ArtistList({
  rows,
  selected,
  names,
}: {
  rows: Listen[];
  selected?: string;
  names?: string[];
}) {
  const list = artists(rows).filter((a) => !names || names.includes(a.name));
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
            <span>{a.plays} plays</span>
          </summary>
          <div className="song-breakdown">
            {a.songs.map((s) => (
              <div key={JSON.stringify([s.title, s.artists])}>
                <span>
                  <strong>{s.title}</strong>
                  <small>{s.artists.join(" · ")}</small>
                </span>
                <span>{s.plays} plays</span>
              </div>
            ))}
          </div>
        </details>
      ))}
    </>
  );
}
function Details({
  day,
  rows,
  status,
  onClose,
  unit,
  zone,
}: {
  day: string;
  rows: Listen[];
  status: string;
  onClose: () => void;
  unit: string;
  zone: string;
}) {
  const list = rows.filter((r) => localDay(r.played_at, zone) === day),
    ranked = artists(list),
    time = duration(list);
  return (
    <Dialog title={label(day) + " · listening"} onClose={onClose}>
      <p className="dialog-intro">
        {status === "unscanned"
          ? "History has not been scanned for this day."
          : `${list.length} observed plays · ${ranked.length} artists · ${status}`}
      </p>
      {status !== "unscanned" && (
        <>
          <p className="notice">
            {time.known
              ? `${recordedTime(time.seconds, unit)} recorded ${unit}`
              : "Listening time unavailable"}{" "}
            · {time.missing} missing durations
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
                  {a.name} · {a.plays} plays
                </summary>
                <div className="song-breakdown">
                  {a.songs.map((s) => (
                    <div key={JSON.stringify([s.title, s.artists])}>
                      <span>{s.title}</span>
                      <span>{s.plays} plays</span>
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
export default function App() {
  const pageName = () =>
    ["overview", "atlas", "calendar", "settings"].includes(
      location.hash.slice(1),
    )
      ? location.hash.slice(1)
      : "overview";
  const [page, setPage] = useState(pageName),
    [theme, setTheme] = useState(() => {
      const t = stored("maloja-theme", "dark");
      try {
        const parsed = JSON.parse(t);
        return typeof parsed === "string" ? parsed : t;
      } catch {
        return t;
      }
    }),
    [unit, setUnit] = useState(stored("viewer-time-unit", "hours"));
  const [zone, setZone] = useState("UTC"),
    today = localDay(new Date().toISOString(), zone);
  const [preset, setPreset] = useState("week"),
    [start, setStart] = useState(shift(today, -7)),
    [end, setEnd] = useState(today),
    [reload, setReload] = useState(0);
  const [month, setMonth] = useState(today.slice(0, 7)),
    [weekOffset, setWeekOffset] = useState(0),
    [query, setQuery] = useState("");
  const [data, setData] = useState<{
      overview: Overview;
      rankings: Rankings;
      activity: Activity;
      comparison: Comparison;
      sync: SyncStatus;
    } | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const [rows, setRows] = useState<Listen[] | null>(null),
    [historyError, setHistoryError] = useState(""),
    [progress, setProgress] = useState(0);
  const [feed, setFeed] = useState<History | null>(null),
    [feedError, setFeedError] = useState(""),
    [feedBusy, setFeedBusy] = useState(false);
  const [selected, setSelected] = useState<string | null>(null),
    [selectedArtist, setSelectedArtist] = useState<string | null>(null);
  const [detail, setDetail] = useState<string | null>(null),
    [zoneDraft, setZoneDraft] = useState(zone),
    [dateError, setDateError] = useState("");
  const validDates =
    /^\d{4}-\d{2}-\d{2}$/.test(start) &&
    /^\d{4}-\d{2}-\d{2}$/.test(end) &&
    start < end &&
    (Date.parse(end) - Date.parse(start)) / 86400000 <= 366;
  const filters: Filters = { start_date: start, end_date: end, timezone: zone };
  useEffect(() => {
    const change = () => {
      setPage(pageName());
      setDetail(null);
      setSelected(null);
    };
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    const t = applyThemeChoice(theme);
    keep("maloja-theme", JSON.stringify(t.id));
  }, [theme]);
  useEffect(() => {
    keep("viewer-time-unit", unit);
  }, [unit]);
  useEffect(() => {
    if (!validDates) {
      setData(null);
      setBusy(false);
      return;
    }
    const abort = new AbortController();
    setDetail(null);
    setBusy(true);
    setData(null);
    setError("");
    setWeekOffset(0);
    Promise.all([
      get<Overview>("stats/overview", filters, abort.signal),
      get<Rankings>("stats/rankings", { ...filters, limit: 50 }, abort.signal),
      get<Activity>("stats/activity", filters, abort.signal),
      get<Comparison>("stats/comparison", filters, abort.signal),
      get<SyncStatus>("sync/status", {}, abort.signal),
    ])
      .then(([overview, rankings, activity, comparison, sync]) =>
        setData({ overview, rankings, activity, comparison, sync }),
      )
      .catch((e) => {
        if (!abort.signal.aborted)
          setError(e instanceof Error ? e.message : "Unable to load history.");
      })
      .finally(() => {
        if (!abort.signal.aborted) setBusy(false);
      });
    return () => abort.abort();
  }, [start, end, zone, reload]);
  const chartEnd = shift(end, -weekOffset * 7),
    chartStart = shift(chartEnd, -7) < start ? start : shift(chartEnd, -7);
  const monthStart = month + "-01",
    monthEnd = (() => {
      const d = new Date(monthStart + "T12:00:00Z");
      d.setUTCMonth(d.getUTCMonth() + 1);
      return d.toISOString().slice(0, 10);
    })();
  const historyStart =
      page === "calendar" ? monthStart : page === "atlas" ? start : chartStart,
    historyEnd =
      page === "calendar" ? monthEnd : page === "atlas" ? end : chartEnd;
  const [calendarActivity, setCalendarActivity] = useState<Activity | null>(
    null,
  );
  useEffect(() => {
    if (page === "settings" || (page !== "calendar" && !validDates)) {
      setRows(null);
      return;
    }
    const abort = new AbortController();
    setRows(null);
    setHistoryError("");
    setProgress(0);
    setCalendarActivity(null);
    const f = {
      start_date: historyStart,
      end_date: historyEnd,
      timezone: zone,
    };
    Promise.all([
      allListens(f, abort.signal, setProgress),
      page === "calendar"
        ? get<Activity>("stats/activity", f, abort.signal)
        : Promise.resolve(null),
    ])
      .then(([items, activity]) => {
        setRows(items);
        setCalendarActivity(activity);
      })
      .catch((e) => {
        if (!abort.signal.aborted)
          setHistoryError(
            e instanceof Error ? e.message : "Unable to load detail.",
          );
      });
    return () => abort.abort();
  }, [page, historyStart, historyEnd, zone, reload]);
  useEffect(() => {
    if (!validDates) {
      setFeed(null);
      setFeedBusy(false);
      return;
    }
    const abort = new AbortController();
    setFeed(null);
    setFeedError("");
    setFeedBusy(true);
    const timer = setTimeout(() => {
      get<History>("listens", { ...filters, q: query, limit: 20 }, abort.signal)
        .then(setFeed)
        .catch((e) => {
          if (!abort.signal.aborted)
            setFeedError(e instanceof Error ? e.message : "Search failed.");
        })
        .finally(() => {
          if (!abort.signal.aborted) setFeedBusy(false);
        });
    }, 200);
    return () => {
      clearTimeout(timer);
      abort.abort();
    };
  }, [start, end, zone, query, reload]);
  function choosePreset(value: string) {
    setPreset(value);
    setDetail(null);
    setSelected(null);
    if (value === "custom") return;
    setEnd(today);
    setStart(
      value === "month"
        ? today.slice(0, 7) + "-01"
        : value === "year"
          ? today.slice(0, 4) + "-01-01"
          : shift(today, -7),
    );
  }
  async function more() {
    if (!feed?.next_cursor || feedBusy) return;
    setFeedBusy(true);
    setFeedError("");
    const expected = feed;
    try {
      const next = await get<History>("listens", {
        ...filters,
        q: query,
        limit: 20,
        cursor: feed.next_cursor,
      });
      setFeed((current) =>
        current === expected
          ? {
              ...next,
              items: [
                ...new Map(
                  [...current.items, ...next.items].map((r) => [r.id, r]),
                ).values(),
              ],
            }
          : current,
      );
    } catch (e) {
      setFeedError(
        e instanceof Error ? e.message : "Unable to load next page.",
      );
    } finally {
      setFeedBusy(false);
    }
  }
  const days =
      page === "calendar"
        ? calendarActivity?.days
        : data?.activity.days.filter(
            (d) => d.date >= chartStart && d.date < chartEnd,
          ),
    max = Math.max(1, ...(days || []).map((d) => d.plays || 0));
  const summary = data?.overview.totals;
  function dateForm(onlyZone = false) {
    return (
      <form
        className="custom-dates"
        onSubmit={(e) => {
          e.preventDefault();
          try {
            new Intl.DateTimeFormat("en", { timeZone: zoneDraft }).format();
            setZone(zoneDraft);
            setDateError("");
          } catch {
            setDateError(
              "Enter a valid IANA timezone, such as UTC or Europe/Helsinki.",
            );
          }
        }}
      >
        {!onlyZone && (
          <>
            <label>
              From (inclusive)
              <input
                type="date"
                value={start}
                onChange={(e) => {
                  setPreset("custom");
                  setStart(e.target.value);
                }}
                required
              />
            </label>
            <label>
              To (exclusive)
              <input
                type="date"
                value={end}
                onChange={(e) => {
                  setPreset("custom");
                  setEnd(e.target.value);
                }}
                required
              />
            </label>
          </>
        )}
        <label>
          Display timezone
          <input
            value={zoneDraft}
            onChange={(e) => setZoneDraft(e.target.value)}
          />
        </label>
        <button>Apply timezone</button>
        {((!onlyZone && !validDates) || dateError) && (
          <p role="alert">
            {dateError ||
              "Choose 1–366 calendar days, with the end after the start."}
          </p>
        )}
      </form>
    );
  }
  const neutral = (title: string) => <Sleeve title={title} />;
  return (
    <>
      <a className="skip" href="#main">
        Skip to listening
      </a>
      <header className="app-header">
        <a className="brand" href="#overview">
          <span>
            maloja<b>.</b>
          </span>
        </a>
        <nav aria-label="Main navigation">
          {["overview", "atlas", "calendar", "settings"].map((p) => (
            <a
              key={p}
              href={"#" + p}
              aria-current={p === page ? "page" : undefined}
            >
              {p[0].toUpperCase() + p.slice(1)}
            </a>
          ))}
        </nav>
        <span className="live-label">IMPORTED HISTORY</span>
      </header>
      <main id="main" className={"page " + page + "-page"}>
        {page === "settings" ? (
          <>
            <div className="page-heading">
              <h1>Settings</h1>
            </div>
            <section className="appearance">
              <h2>Theme</h2>
              <fieldset className="theme-options">
                <legend className="sr-only">Appearance theme</legend>
                {THEMES.map((t) => (
                  <label
                    className={
                      "theme-option " + (theme === t.id ? "selected" : "")
                    }
                    key={t.id}
                  >
                    <input
                      type="radio"
                      name="theme"
                      checked={theme === t.id}
                      onChange={() => setTheme(t.id)}
                    />
                    <span
                      className="theme-preview"
                      style={{
                        background: t.colors.bg,
                        borderColor: t.colors["line-strong"],
                      }}
                      aria-hidden="true"
                    >
                      <span
                        style={{
                          background: t.colors.accent,
                          width: "40%",
                          height: 8,
                        }}
                      />
                      <span
                        style={{
                          background: t.colors["surface-2"],
                          height: 45,
                          border: "1px solid " + t.colors["line-strong"],
                        }}
                      />
                    </span>
                    <span className="theme-option-label">
                      {t.label}
                      <small>{t.mode}</small>
                    </span>
                  </label>
                ))}
              </fieldset>
            </section>
          </>
        ) : (
          <>
            <div className="page-heading">
              <div>
                <span className="eyebrow">YOUR LISTENING, FROM MALOJA</span>
                <h1>
                  {page === "overview"
                    ? "Your music, in focus."
                    : page === "atlas"
                      ? "Everything is connected."
                      : "Listening calendar"}
                </h1>
                <p>
                  {label(page === "calendar" ? monthStart : start)} —{" "}
                  {label(page === "calendar" ? monthEnd : end)} (end exclusive)
                  · {zone}
                </p>
              </div>
              {page !== "calendar" && (
                <div className="timeframe">
                  <label htmlFor="period">Timeframe</label>
                  <select
                    id="period"
                    value={preset}
                    onChange={(e) => choosePreset(e.target.value)}
                  >
                    <option value="week">Last 7 completed days</option>
                    <option value="month">This month, completed days</option>
                    <option value="year">This year, completed days</option>
                    <option value="custom">Custom dates</option>
                  </select>
                  <button onClick={() => setReload((n) => n + 1)}>
                    Refresh
                  </button>
                </div>
              )}
            </div>
            {dateForm(page === "calendar")}
            {busy && (
              <p role="status" className="notice">
                Loading imported statistics…
              </p>
            )}
            {error && (
              <p role="alert" className="notice">
                {error}{" "}
                <button onClick={() => setReload((n) => n + 1)}>Retry</button>
              </p>
            )}
            {data && (
              <section className="sync-notice" aria-label="Import coverage">
                <strong>
                  {data.sync.state === "error"
                    ? "Maloja refresh failed; showing committed history"
                    : data.sync.state === "syncing"
                      ? "Import in progress"
                      : "Imported listening history"}
                </strong>
                <span>
                  Last success:{" "}
                  {data.sync.last_success_at
                    ? new Date(data.sync.last_success_at).toLocaleString(
                        undefined,
                        { timeZone: zone },
                      )
                    : "Not imported yet"}{" "}
                  · Scanned through:{" "}
                  {data.sync.coverage.covered_to || "Not scanned"}
                </span>
                {data.sync.last_error && (
                  <span>{data.sync.last_error.message}</span>
                )}
                {data.sync.backfill_pending && (
                  <span>Older history is still being imported.</span>
                )}
                {data.activity.days.some(
                  (d) => d.scan_status !== "scanned",
                ) && (
                  <span>
                    Selected totals are provisional: this range includes partial
                    or unscanned dates.
                  </span>
                )}
              </section>
            )}
            {page === "overview" && data && summary && (
              <>
                <section className="stat-grid">
                  <div className="stat">
                    <span className="stat-label">OBSERVED PLAYS</span>
                    <strong>{fmt(summary.plays)}</strong>
                    <small>{fmt(summary.unique_tracks)} distinct tracks</small>
                  </div>
                  <button
                    className="stat time-stat"
                    onClick={() =>
                      setUnit(unit === "hours" ? "minutes" : "hours")
                    }
                    aria-label={
                      "Show recorded time in " +
                      (unit === "hours" ? "minutes" : "hours")
                    }
                  >
                    <span className="stat-label">RECORDED LISTENING TIME</span>
                    <strong>
                      {summary.plays_with_duration
                        ? recordedTime(summary.known_duration_seconds, unit)
                        : "Unavailable"}
                      <small>{summary.plays_with_duration ? unit : ""}</small>
                    </strong>
                    <small>
                      {summary.plays_without_duration} listens without duration
                      · click to switch
                    </small>
                  </button>
                  <div className="stat">
                    <span className="stat-label">CREDITED ARTISTS</span>
                    <strong>{fmt(summary.unique_artists)}</strong>
                    <small>
                      {data.rankings.artists[0]?.artist ||
                        "No observed artists"}
                    </small>
                  </div>
                  <div className="stat">
                    <span className="stat-label">GENRES</span>
                    <strong className="unavailable">Unavailable</strong>
                    <small>
                      The imported API does not supply genre metadata.
                    </small>
                  </div>
                </section>
                <p className="notice">
                  Previous period:{" "}
                  {data.comparison.play_delta === null
                    ? "Comparison unavailable until both periods are scanned"
                    : `${data.comparison.play_delta >= 0 ? "+" : ""}${data.comparison.play_delta} plays`}
                  {data.comparison.play_delta_pct !== null
                    ? ` (${data.comparison.play_delta_pct}%)`
                    : ""}
                </p>
                <div className="overview-middle">
                  <section className="panel week-panel">
                    <div className="section-heading">
                      <div>
                        <span className="eyebrow">
                          THE RHYTHM OF YOUR LISTENING
                        </span>
                        <h2>A week, accounted for.</h2>
                        <p>
                          {label(chartStart)} — {label(chartEnd)} (end
                          exclusive)
                        </p>
                      </div>
                      <div className="week-nav">
                        <button
                          aria-label="Previous week"
                          disabled={chartStart <= start}
                          onClick={() => setWeekOffset((n) => n + 1)}
                        >
                          ‹
                        </button>
                        <button
                          aria-label="Next week"
                          disabled={!weekOffset}
                          onClick={() => setWeekOffset((n) => n - 1)}
                        >
                          ›
                        </button>
                      </div>
                    </div>
                    {historyError ? (
                      <p role="alert">{historyError}</p>
                    ) : (
                      <>
                        <div
                          className="daily-chart"
                          style={
                            {
                              "--days": days?.length || 7,
                            } as React.CSSProperties
                          }
                        >
                          {days?.map((day) => {
                            const dayRows = rows?.filter(
                              (r) => localDay(r.played_at, zone) === day.date,
                            );
                            return (
                              <div className="day-column" key={day.date}>
                                <span className="day-total">
                                  {day.plays === null ? "Unknown" : day.plays}
                                </span>
                                <div className="bar-space">
                                  {day.scan_status === "unscanned" ? (
                                    <span className="unscanned">
                                      Not scanned
                                    </span>
                                  ) : (
                                    <div
                                      className="day-stack"
                                      style={{
                                        height:
                                          Math.max(
                                            2,
                                            ((day.plays || 0) / max) * 100,
                                          ) + "%",
                                      }}
                                    >
                                      {dayRows ? (
                                        segments(dayRows).map((s) => (
                                          <button
                                            key={s.name}
                                            title={`${s.name}: ${s.count} assigned listens`}
                                            aria-label={`${day.date}, ${s.name}, explore songs`}
                                            className={
                                              "stack-segment segment-" + s.rank
                                            }
                                            style={{ flexGrow: s.count }}
                                            onClick={() => setDetail(day.date)}
                                          >
                                            <span className="segment-artist">
                                              {s.name}
                                            </span>
                                          </button>
                                        ))
                                      ) : (
                                        <span>Loading…</span>
                                      )}
                                    </div>
                                  )}
                                </div>
                                <button
                                  className="chart-day"
                                  disabled={
                                    !dayRows || day.scan_status === "unscanned"
                                  }
                                  onClick={() => setDetail(day.date)}
                                >
                                  {label(day.date)}
                                  <small>{day.scan_status}</small>
                                </button>
                              </div>
                            );
                          })}
                        </div>
                        <p className="chart-hint">
                          Others is at the bottom. Each listen appears once:
                          collaborations are assigned to their highest-ranked
                          credited artist. Artist detail retains all credits.
                        </p>
                      </>
                    )}
                  </section>
                  <section className="panel">
                    <h2>In rotation</h2>
                    {data.rankings.artists.length ? (
                      data.rankings.artists.slice(0, 6).map((a, i) => (
                        <div className="rotation-row" key={a.artist}>
                          <span>{i + 1}</span>
                          <span className="rotation-name">
                            <strong>{a.artist}</strong>
                          </span>
                          <span>{a.plays} plays</span>
                        </div>
                      ))
                    ) : (
                      <p className="empty">
                        No imported listens in this timeframe.
                      </p>
                    )}
                  </section>
                </div>
                <section className="feed-panel">
                  <div className="feed-heading">
                    <h2>Listening feed</h2>
                    <label className="feed-search">
                      Search
                      <input
                        aria-label="Search listening history"
                        type="search"
                        value={query}
                        onChange={(e) => setQuery(e.target.value)}
                        placeholder="Track, artist or album"
                      />
                    </label>
                  </div>
                  {feedBusy && !feed && <p role="status">Loading listens…</p>}
                  {feedError && <p role="alert">{feedError}</p>}
                  {feed?.items.length === 0 && (
                    <p className="empty">
                      No imported listens match this range and search.
                    </p>
                  )}
                  {feed?.items.map((row) => (
                    <div className="live-feed-row" key={row.id}>
                      <time dateTime={row.played_at}>
                        {new Date(row.played_at).toLocaleString(undefined, {
                          timeZone: zone,
                        })}
                      </time>
                      {neutral(row.album || row.title)}
                      <span>
                        <strong>{row.title}</strong>
                        <small>{row.artists.join(" · ")}</small>
                      </span>
                      <span>{row.album || "Album not supplied"}</span>
                      <small>
                        {row.duration_seconds === null
                          ? "Duration unavailable"
                          : Math.floor(row.duration_seconds / 60) +
                            ":" +
                            String(row.duration_seconds % 60).padStart(2, "0")}
                      </small>
                    </div>
                  ))}
                  {feed?.next_cursor && (
                    <button
                      className="day-all"
                      disabled={feedBusy}
                      onClick={more}
                    >
                      {feedBusy ? "Loading…" : "More listens"}
                    </button>
                  )}
                </section>
              </>
            )}
            {page !== "overview" && historyError && (
              <p className="notice" role="alert">
                {historyError}{" "}
                <button onClick={() => setReload((n) => n + 1)}>Retry</button>
              </p>
            )}
            {page !== "overview" && rows === null && !historyError && (
              <p className="notice" role="status">
                Loading complete imported history for this view… {fmt(progress)}{" "}
                listens loaded.
              </p>
            )}
            {page === "atlas" &&
              rows !== null &&
              (() => {
                const nodes = artists(rows).slice(0, 24),
                  edges = connections(rows),
                  active =
                    nodes.find((a) => a.name === selectedArtist) || nodes[0],
                  points = new Map(
                    nodes.map((a, i) => [
                      a.name,
                      {
                        x:
                          50 +
                          Math.cos(
                            (i / Math.max(nodes.length, 1)) * Math.PI * 2,
                          ) *
                            34,
                        y:
                          50 +
                          Math.sin(
                            (i / Math.max(nodes.length, 1)) * Math.PI * 2,
                          ) *
                            34,
                      },
                    ]),
                  );
                return (
                  <>
                    <p className="notice">
                      Up to 24 most-played artists in the selected range. Lines
                      represent shared artist credits in imported listens; they
                      are not recommendations. Artwork and genres are not
                      supplied by the current API.
                    </p>
                    {nodes.length === 0 ? (
                      <p className="empty">
                        No imported artists in this timeframe.
                      </p>
                    ) : (
                      <div className="atlas-layout">
                        <section className="atlas-canvas">
                          <div
                            className="real-map"
                            role="group"
                            aria-label="Artist collaboration map"
                          >
                            <svg
                              viewBox="0 0 100 100"
                              preserveAspectRatio="none"
                              aria-hidden="true"
                            >
                              {edges
                                .filter(
                                  (e) => points.has(e.a) && points.has(e.b),
                                )
                                .map((e) => (
                                  <line
                                    key={JSON.stringify([e.a, e.b])}
                                    x1={points.get(e.a)!.x}
                                    y1={points.get(e.a)!.y}
                                    x2={points.get(e.b)!.x}
                                    y2={points.get(e.b)!.y}
                                  />
                                ))}
                            </svg>
                            {nodes.map((a) => (
                              <button
                                className={
                                  "real-node " +
                                  (active?.name === a.name ? "selected" : "")
                                }
                                key={a.name}
                                style={{
                                  left: points.get(a.name)!.x + "%",
                                  top: points.get(a.name)!.y + "%",
                                }}
                                onClick={() => setSelectedArtist(a.name)}
                                aria-pressed={active?.name === a.name}
                              >
                                <span>{a.name}</span>
                                <small>{a.plays} credited plays</small>
                              </button>
                            ))}
                          </div>
                          {edges.length === 0 && (
                            <p className="notice">
                              No shared artist credits in this timeframe.
                            </p>
                          )}
                        </section>
                        <aside className="atlas-detail">
                          <h2>{active?.name}</h2>
                          <ArtistList
                            rows={rows}
                            names={active ? [active.name] : []}
                          />
                        </aside>
                      </div>
                    )}
                  </>
                );
              })()}
            {page === "calendar" && (
              <>
                <div className="calendar-heading">
                  <label>
                    Month{" "}
                    <input
                      type="month"
                      value={month}
                      min="0001-01"
                      max="9999-11"
                      onChange={(e) => {
                        if (
                          /^\d{4}-\d{2}$/.test(e.target.value) &&
                          e.target.validity.valid
                        ) {
                          setMonth(e.target.value);
                          setSelected(null);
                        }
                      }}
                    />
                  </label>
                  <h2>
                    {new Date(monthStart + "T12:00:00Z").toLocaleDateString(
                      undefined,
                      { timeZone: "UTC", month: "long", year: "numeric" },
                    )}
                  </h2>
                </div>
                <p className="notice">
                  Album names come from imported listens. The API does not
                  provide artwork; neutral sleeves identify albums without
                  inventing images. Unscanned dates are unavailable, not zero.
                </p>
                <div className="calendar-layout">
                  <section className="month-view">
                    <div className="weekdays">
                      {["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map(
                        (s) => (
                          <span key={s}>{s}</span>
                        ),
                      )}
                    </div>
                    <div className="month-grid">
                      {Array.from(
                        {
                          length:
                            (new Date(monthStart + "T12:00:00Z").getUTCDay() +
                              6) %
                            7,
                        },
                        (_, i) => (
                          <div className="blank-day" key={"blank" + i} />
                        ),
                      )}
                      {calendarActivity?.days.map((day) => {
                        const list =
                            rows?.filter(
                              (r) => localDay(r.played_at, zone) === day.date,
                            ) || [],
                          album = topAlbum(list);
                        return (
                          <button
                            key={day.date}
                            className={
                              "calendar-cell " +
                              (selected === day.date ? "selected" : "")
                            }
                            disabled={day.scan_status === "unscanned"}
                            onClick={() => setSelected(day.date)}
                            aria-label={`${day.date}: ${album?.title || "Album unavailable"}, ${day.plays ?? "unknown"} plays, ${day.scan_status}`}
                          >
                            <span>{Number(day.date.slice(-2))}</span>
                            {day.scan_status === "unscanned" ? (
                              <span className="unscanned">Not scanned</span>
                            ) : rows === null ? (
                              <span>Loading…</span>
                            ) : album ? (
                              <Sleeve title={album.title} />
                            ) : (
                              <span>
                                {day.plays === 0
                                  ? "No listens"
                                  : "Album not supplied"}
                              </span>
                            )}
                            <small>
                              {day.plays ?? "Unknown"} · {day.scan_status}
                            </small>
                          </button>
                        );
                      })}
                    </div>
                  </section>
                  <aside className="calendar-detail">
                    {selected && rows ? (
                      (() => {
                        const list = rows.filter(
                            (r) => localDay(r.played_at, zone) === selected,
                          ),
                          album = topAlbum(list);
                        return (
                          <>
                            <h2>{label(selected)}</h2>
                            {album ? (
                              <>
                                <Sleeve title={album.title} large />
                                <h3>{album.title}</h3>
                                <p>
                                  {album.artists.join(" · ")} · {album.plays}{" "}
                                  plays
                                </p>
                              </>
                            ) : (
                              <p>No album metadata for this day.</p>
                            )}
                            <button
                              className="day-all"
                              onClick={() => setDetail(selected)}
                            >
                              Explore artists and songs
                            </button>
                          </>
                        );
                      })()
                    ) : (
                      <p>Select a scanned day to explore its listening.</p>
                    )}
                  </aside>
                </div>
              </>
            )}
          </>
        )}
      </main>
      <footer className="app-footer">
        <span>Maloja Viewer · Imported history</span>
        <span>
          Read-only · Metadata unavailable when not supplied by the API
        </span>
      </footer>
      {detail && rows && (
        <Details
          day={detail}
          rows={rows}
          zone={zone}
          status={
            (page === "calendar"
              ? calendarActivity?.days
              : data?.activity.days
            )?.find((d) => d.date === detail)?.scan_status || "partial"
          }
          onClose={() => setDetail(null)}
          unit={unit}
        />
      )}
    </>
  );
}
