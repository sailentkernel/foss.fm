import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { get, allListens, APIError, setSessionAccount } from "./api/client";
import type {
  Activity,
  Comparison,
  Filters,
  History,
  Listen,
  Overview,
  Profile,
  Rankings,
  Settings,
  SyncStatus,
} from "./api/client";
import { AccountSettings, SignIn } from "./components/Account";
import { ErrorPage, isPageError, LoadFailure } from "./components/ErrorPage";
import { SourceForm, SyncDetails } from "./components/SourceSettings";
import { ArtworkEditor, ArtworkImage, PhotoCredit, useArtwork } from "./components/Artwork";
import {
  artists,
  connections,
  duration,
  label,
  localDay,
  localTimestamp,
  segments,
  shift,
  topAlbum,
  recordedTime,
  validZone,
} from "./model";
const Admin = lazy(() => import("./pages/Admin"));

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
const missingTime = (n: number) => `${fmt(n)} ${n === 1 ? "listen" : "listens"} without duration`;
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
            {time.known || time.estimated
              ? `${time.estimated ? "≈ " : ""}${recordedTime(time.seconds, unit)} ${unit}`
              : list.length ? "Listening time unavailable" : `0 ${unit}`}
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
  const status = Number(document.querySelector('meta[name="viewer-page-status"]')?.getAttribute("content"));
  const isAdminPage = location.pathname === "/admin" || location.pathname === "/admin/";
  const missingPage = !isAdminPage && location.pathname !== "/";
  const [profile, setProfile] = useState<Profile | null | undefined>();
  const [error, setError] = useState<Error | null>(null);
  const [attempt, setAttempt] = useState(0);
  const updateProfile = useCallback((next: Profile | null) => {
    setSessionAccount(next?.username);
    setProfile(next);
  }, []);

  useEffect(() => {
    if (isPageError(status) || missingPage) return;
    const controller = new AbortController();
    setError(null);
    get<Profile>("auth/session", {}, controller.signal, false).then((current) => {
      if (!controller.signal.aborted) updateProfile(current);
    }).catch((err) => {
      if (controller.signal.aborted) return;
      if (err instanceof APIError && err.status === 401) updateProfile(null);
      else setError(err as Error);
    });
    return () => controller.abort();
  }, [attempt, missingPage, status, updateProfile]);

  const username = profile?.username;
  useEffect(() => {
    if (!username) return;
    const controller = new AbortController();
    function check() {
      if (document.visibilityState === "visible") {
        void get<Profile>("auth/session", {}, controller.signal).catch(() => {});
      }
    }
    const ended = (event: Event) => {
      if ((event as CustomEvent<string>).detail === username) updateProfile(null);
    };
    document.addEventListener("visibilitychange", check);
    window.addEventListener("pageshow", check);
    window.addEventListener("viewer-session-ended", ended);
    const timer = setInterval(check, 60_000);
    return () => {
      controller.abort();
      clearInterval(timer);
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("pageshow", check);
      window.removeEventListener("viewer-session-ended", ended);
    };
  }, [username, updateProfile]);

  useEffect(() => {
    applyThemeChoice(username ? stored("viewer:" + username + ":theme", "dark") : "dark");
  }, [username]);

  if (isPageError(status)) return <ErrorPage status={status} onRetry={status >= 500 ? () => location.reload() : undefined} />;
  if (missingPage) return <ErrorPage status={404} />;
  if (error) return <LoadFailure error={error} onRetry={() => setAttempt((value) => value + 1)} />;
  if (profile === undefined) return <SessionLoading />;
  if (!profile) return <SignIn admin={isAdminPage} onSignedIn={(next) => {
    if (next.is_admin && !isAdminPage) history.replaceState(null, "", "/admin");
    updateProfile(next);
  }} />;
  if (isAdminPage) {
    if (!profile.is_admin) return <ErrorPage status={403} message="This area is restricted to the Viewer administrator." />;
    return <Suspense fallback={<SessionLoading />}>
      <Admin profile={profile} onSignOut={() => updateProfile(null)} />
    </Suspense>;
  }
  return <SignedIn key={profile.username} profile={profile} onProfile={updateProfile} onSignOut={() => updateProfile(null)} />;
}

function SessionLoading() {
  return <main className="auth-page">
    <section className="auth-card">
      <div className="brand"><span>maloja<b>.</b></span></div>
      <p role="status">Loading Viewer…</p>
    </section>
  </main>;
}

type AccountProps = {
  profile: Profile;
  onProfile: (next: Profile) => void;
  onSignOut: () => void;
};

function SignedIn({ profile, onProfile, onSignOut }: AccountProps) {
  const [settings, setSettings] = useState<Settings | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const [loadVersion, setLoadVersion] = useState(0);
  const [sync, setSync] = useState<SyncStatus | null>(null);
  const [syncError, setSyncError] = useState("");
  const [pollVersion, setPollVersion] = useState(0);
  const refresh = useCallback(() => setPollVersion((version) => version + 1), []);
  const sourceID = settings?.source_id;
  useEffect(() => {
    const controller = new AbortController();
    setError(null);
    get<Settings>("settings", {}, controller.signal)
      .then((current) => { if (!controller.signal.aborted) setSettings(current); })
      .catch((err) => { if (!controller.signal.aborted) setError(err as Error); });
    return () => controller.abort();
  }, [loadVersion]);
  useEffect(() => {
    if (!sourceID) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      let delay = 15_000 + Math.random() * 3000;
      try {
        if (document.visibilityState === "hidden") return;
        const status = await get<SyncStatus>("sync/status", {}, controller.signal);
        if (controller.signal.aborted) return;
        if (status.source_id !== sourceID) {
          setSettings(null);
          setSync(null);
          setLoadVersion((version) => version + 1);
          return;
        }
        setSync((prior) => JSON.stringify(prior) === JSON.stringify(status) ? prior : status);
        setSyncError("");
        if (status.state === "syncing") delay = 1000;
      } catch (err) {
        if (!controller.signal.aborted) setSyncError((err as Error).message);
      } finally {
        if (!controller.signal.aborted) timer = setTimeout(poll, delay);
      }
    }
    function onVisibility() {
      if (document.visibilityState === "visible") refresh();
    }
    document.addEventListener("visibilitychange", onVisibility);
    void poll();
    return () => {
      controller.abort();
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [sourceID, pollVersion, refresh]);

  function saved(next: Settings) {
    if (next.source_id !== sourceID) {
      location.hash = "overview";
      setSync(null);
      setSyncError("");
    }
    setSettings(next);
    refresh();
  }

  if (!settings && error) return <LoadFailure error={error} onRetry={() => setLoadVersion((version) => version + 1)} />;
  if (!settings || !settings.configured) {
    return (
      <main className="page setup-page">
        <div className="brand"><span>maloja<b>.</b></span></div>
        {settings ? (
          <>
            <h1>Connect to Maloja</h1>
            <SourceForm settings={settings} onSaved={saved} />
            {profile.is_admin && <a className="settings-link" href="/admin">Administration</a>}
            <div className="setup-account"><AccountSettings profile={profile} onProfile={onProfile} onSignOut={onSignOut} /></div>
          </>
        ) : <p role="status">Loading Viewer settings…</p>}
      </main>
    );
  }
  return (
    <Dashboard key={settings.source_id} settings={settings} onSaved={saved}
      sync={sync?.source_id === settings.source_id ? sync : null}
      syncError={syncError} refreshSync={refresh} profile={profile} onProfile={onProfile} onSignOut={onSignOut} />
  );
}

function Dashboard({ settings, onSaved, sync, syncError, refreshSync, profile, onProfile, onSignOut }: AccountProps & {
  settings: Settings;
  onSaved: (value: Settings) => void;
  sync: SyncStatus | null;
  syncError: string;
  refreshSync: () => void;
}) {
  const pageName = () =>
    ["overview", "atlas", "calendar", "settings"].includes(
      location.hash.slice(1),
    )
      ? location.hash.slice(1)
      : "overview";
  const preferenceKey = "viewer:" + profile.username + ":";
  const [page, setPage] = useState(pageName),
    [theme, setTheme] = useState(() => stored(preferenceKey + "theme", "dark")),
    [unit, setUnit] = useState(() => stored(preferenceKey + "time-unit", "hours"));
  const [zone, setZone] = useState(settings.source_timezone),
    today = localDay(new Date().toISOString(), zone);
  const [preset, setPreset] = useState("lifetime"),
    [customStart, setCustomStart] = useState(""),
    [customEnd, setCustomEnd] = useState(""),
    [reload, setReload] = useState(0);
  const [month, setMonth] = useState(today.slice(0, 7)),
    [weekOffset, setWeekOffset] = useState(0),
    [query, setQuery] = useState("");
  const [data, setData] = useState<{
      overview: Overview;
      rankings: Rankings;
      comparison: Comparison | null;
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
  const [editingArtwork, setEditingArtwork] = useState<{
    kind: "album" | "artist"; title: string; reference: string;
  } | null>(null);
  const ready = !!sync?.coverage.covered_from;
  const dataRevision = sync?.data_revision;
  const lifetime = preset === "lifetime";
  const importedStart = sync?.coverage.covered_from
    ? localDay(sync.coverage.covered_from, zone) : today;
  const importedEnd = sync?.coverage.covered_to
    ? shift(localDay(new Date(Date.parse(sync.coverage.covered_to) - 1000).toISOString(), zone), 1)
    : shift(today, 1);
  const start = lifetime ? importedStart
    : preset === "custom" ? customStart
    : preset === "month" ? today.slice(0, 7) + "-01"
    : preset === "year" ? today.slice(0, 4) + "-01-01"
    : shift(today, -6);
  const end = lifetime ? importedEnd : preset === "custom" ? customEnd : shift(today, 1);
  const validDates =
    /^\d{4}-\d{2}-\d{2}$/.test(start) &&
    /^\d{4}-\d{2}-\d{2}$/.test(end) &&
    start < end &&
    (lifetime || (Date.parse(end) - Date.parse(start)) / 86400000 <= 366);
  const filters: Filters = { start_date: start, end_date: end, timezone: zone };
  const maxWeekOffset = validDates ? Math.floor((Date.parse(end) - Date.parse(start) - 1) / 604800000) : 0;
  const chartEnd = validDates ? shift(end, -Math.min(weekOffset, maxWeekOffset) * 7) : today;
  const weekStart = shift(chartEnd, -7);
  const chartStart = validDates && weekStart < start ? start : weekStart;
  useEffect(() => {
    const change = () => {
      setPage(pageName());
      setDetail(null);
      setSelected(null);
      setEditingArtwork(null);
    };
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    const t = applyThemeChoice(theme);
    keep(preferenceKey + "theme", t.id);
  }, [theme, preferenceKey]);
  useEffect(() => {
    keep(preferenceKey + "time-unit", unit);
  }, [unit, preferenceKey]);
  useEffect(() => {
    setDetail(null);
    setData(null);
    setWeekOffset(0);
  }, [preset, start, end, zone]);
  useEffect(() => {
    if (!ready || !validDates || page !== "overview") {
      setBusy(false);
      return;
    }
    const abort = new AbortController();
    setBusy(true);
    setError("");
    Promise.all([
      get<Overview>("stats/overview", filters, abort.signal),
      get<Rankings>("stats/rankings", { ...filters, limit: 6 }, abort.signal),
      lifetime ? Promise.resolve(null) : get<Comparison>("stats/comparison", filters, abort.signal),
    ])
      .then(([overview, rankings, comparison]) => {
        if (!abort.signal.aborted) setData({ overview, rankings, comparison });
      })
      .catch((e) => {
        if (!abort.signal.aborted)
          setError(e instanceof Error ? e.message : "Unable to load history.");
      })
      .finally(() => {
        if (!abort.signal.aborted) setBusy(false);
      });
    return () => abort.abort();
  }, [page, preset, start, end, zone, reload, ready, dataRevision]);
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
  const [periodActivity, setPeriodActivity] = useState<Activity | null>(
    null,
  );
  useEffect(() => {
    setRows(null);
    setPeriodActivity(null);
  }, [page, historyStart, historyEnd, zone]);
  useEffect(() => {
    if (!ready || page === "settings" || (page !== "calendar" && !validDates)) {
      return;
    }
    const abort = new AbortController();
    setHistoryError("");
    setProgress(0);
    const f = {
      start_date: historyStart,
      end_date: historyEnd,
      timezone: zone,
    };
    Promise.all([
      allListens(f, abort.signal, setProgress),
      page !== "atlas"
        ? get<Activity>("stats/activity", f, abort.signal)
        : Promise.resolve(null),
    ])
      .then(([items, activity]) => {
        if (!abort.signal.aborted) {
          setRows(items);
          setPeriodActivity(activity);
        }
      })
      .catch((e) => {
        if (!abort.signal.aborted)
          setHistoryError(
            e instanceof Error ? e.message : "Unable to load detail.",
          );
      });
    return () => abort.abort();
  }, [page, preset, historyStart, historyEnd, zone, reload, ready, dataRevision, validDates]);
  useEffect(() => {
    setFeed(null);
  }, [preset, start, end, zone, query, page]);
  useEffect(() => {
    if (!ready || page !== "overview" || !validDates) {
      setFeedBusy(false);
      return;
    }
    const abort = new AbortController();
    setFeedError("");
    setFeedBusy(true);
    const timer = setTimeout(() => {
      get<History>("listens", { ...filters, q: query, limit: 20 }, abort.signal)
        .then((result) => { if (!abort.signal.aborted) setFeed(result); })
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
  }, [preset, start, end, zone, query, reload, page, ready, dataRevision, validDates]);
  function choosePreset(value: string) {
    if (value === "custom") {
      setCustomStart(lifetime ? shift(importedEnd, -7) : start);
      setCustomEnd(lifetime ? importedEnd : end);
    }
    setWeekOffset(0);
    setPreset(value);
    setDetail(null);
    setSelected(null);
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
  const days = periodActivity?.days,
    max = Math.max(1, ...(days || []).map((d) => d.plays || 0));
  const summary = data?.overview.totals;
  const estimatedPlays = summary?.plays_with_estimated_duration ?? 0;
  const missingDurations = (summary?.plays_without_duration ?? 0) - estimatedPlays;
  function dateForm(showDates: boolean) {
    return (
      <form
        className="custom-dates"
        onSubmit={(e) => {
          e.preventDefault();
          const selected = zoneDraft.trim();
          if (validZone(selected)) {
            setZone(selected);
            setDateError("");
          } else {
            setDateError(
              "Enter an IANA timezone, UTC, or a fixed offset such as +02:00.",
            );
          }
        }}
      >
        {showDates && (
          <>
            <label>
              From (inclusive)
              <input
                type="date"
                value={start}
                onChange={(e) => setCustomStart(e.target.value)}
                required
              />
            </label>
            <label>
              To (exclusive)
              <input
                type="date"
                value={end}
                onChange={(e) => setCustomEnd(e.target.value)}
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
        {((showDates && !validDates) || dateError) && (
          <p role="alert">
            {dateError ||
              "Choose 1–366 calendar days, with the end after the start."}
          </p>
        )}
      </form>
    );
  }
  const calendarAlbums = useMemo(() => {
    const result = new Map<string, ReturnType<typeof topAlbum>>();
    if (page !== "calendar" || !rows || !periodActivity) return result;
    const grouped = new Map<string, Listen[]>();
    for (const row of rows) {
      const date = localDay(row.played_at, zone);
      const list = grouped.get(date) ?? [];
      list.push(row);
      grouped.set(date, list);
    }
    for (const date of periodActivity.days) result.set(date.date, topAlbum(grouped.get(date.date) ?? []));
    return result;
  }, [page, rows, periodActivity, zone]);
  const atlasNodes = useMemo(() => page === "atlas" && rows ? artists(rows).slice(0, 24) : [], [page, rows]);
  const activeArtist = atlasNodes.find((artist) => artist.name === selectedArtist) ?? atlasNodes[0];
  const albumIDs = page === "overview"
    ? feed?.items.filter((row) => row.album).map((row) => row.id) ?? []
    : Array.from(calendarAlbums.values()).flatMap((album) => album ? [album.listenID] : []);
  const artistNames = page === "overview"
    ? data?.rankings.artists.slice(0, 6).map((artist) => artist.artist) ?? []
    : activeArtist ? [activeArtist.name] : [];
  const artwork = useArtwork(settings.source_id, settings.online_artwork, albumIDs, artistNames, dataRevision);
  const currentArtwork = editingArtwork
    ? artwork.batch[editingArtwork.kind === "album" ? "albums" : "artists"][editingArtwork.reference]
    : undefined;
  function editableArtwork(kind: "album" | "artist", title: string, reference: string, large = false) {
    const item = artwork.batch[kind === "album" ? "albums" : "artists"][reference];
    const image = <ArtworkImage title={title} kind={kind} item={item} large={large} />;
    return (
      <div className="editable-artwork">
        {item ? <button className="artwork-button" aria-label={`Edit artwork for ${title}`}
          onClick={() => setEditingArtwork({ kind, title, reference })}>{image}</button> : image}
        {kind === "artist" && <PhotoCredit item={item} />}
      </div>
    );
  }
  const syncDetails = <SyncDetails status={sync} error={syncError} zone={settings.source_timezone} refresh={refreshSync} />;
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
          {profile.is_admin && <a href="/admin">Admin</a>}
        </nav>
        <span className="live-label">IMPORTED HISTORY</span>
      </header>
      <main id="main" className={"page " + page + "-page"}>
        {page === "settings" ? (
          <>
            <div className="page-heading">
              <h1>Settings</h1>
            </div>
            <AccountSettings profile={profile} onProfile={onProfile} onSignOut={onSignOut} />
            <section className="settings-panel">
              <h2>Maloja source</h2>
              <p>A different server URL or source timezone uses a separate history database.</p>
              <SourceForm settings={settings} onSaved={onSaved} />
            </section>
            <section className="settings-panel">
              <h2>Sync</h2>
              <p>Automatic sync runs every {settings.sync_interval_seconds >= 60
                ? `${fmt(settings.sync_interval_seconds / 60)} minutes`
                : `${fmt(settings.sync_interval_seconds)} seconds`} while Viewer is running.</p>
              {syncDetails}
            </section>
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
        ) : !ready ? (
          <section className="settings-panel import-panel" aria-label="Initial history import">
            <h1>Importing listening history</h1>
            {sync?.state !== "error" && !syncError && <progress aria-label="Import in progress" />}
            <p>Overview opens after the first date window commits.</p>
            {syncDetails}
            <a className="settings-link" href="#settings">Edit Maloja settings</a>
          </section>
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
                  {page === "calendar"
                    ? `${label(monthStart, true)} – ${label(shift(monthEnd, -1), true)}`
                    : lifetime
                      ? `Imported history · ${label(start, true)} – ${label(shift(end, -1), true)}`
                      : validDates ? `${label(start, true)} – ${label(shift(end, -1), true)}` : "Select a valid date range"}
                  {" · "}{zone}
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
                    <option value="lifetime">Lifetime</option>
                    <option value="week">Last 7 days</option>
                    <option value="month">This month</option>
                    <option value="year">This year</option>
                    <option value="custom">Custom dates</option>
                  </select>
                </div>
              )}
            </div>
            {dateForm(page !== "calendar" && preset === "custom")}
            {busy && !data && (
              <p role="status" className="notice">
                Loading imported statistics…
              </p>
            )}
            {page === "overview" && error && (
              <p role="alert" className="notice">
                {error}{" "}
                <button onClick={() => setReload((n) => n + 1)}>Retry</button>
              </p>
            )}
            <section className="sync-notice" aria-label="Import coverage">
              {syncDetails}
              {!settings.online_artwork && <span>Enable online artwork in <a href="#settings">Settings</a> to fetch missing images.</span>}
              {days?.some((day) => day.scan_status !== "scanned") && (
                <span>Selected totals include only imported history. Partial and unscanned dates are marked below.</span>
              )}
            </section>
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
                      "Show listening time in " +
                      (unit === "hours" ? "minutes" : "hours")
                    }
                  >
                    <span className="stat-label">TOTAL LISTENING TIME</span>
                    {(!summary.plays || summary.plays_with_duration || estimatedPlays) ? (
                      <strong>
                        {estimatedPlays > 0 && "≈"}
                        {recordedTime(summary.known_duration_seconds + (summary.estimated_duration_seconds ?? 0), unit)}
                        <small>{unit}</small>
                      </strong>
                    ) : <strong className="unavailable">Unavailable</strong>}
                    <small>
                      {[
                        estimatedPlays > 0 && `${fmt(estimatedPlays)} estimated from track length`,
                        missingDurations > 0 && missingTime(missingDurations),
                      ].filter(Boolean).join(" · ") || "Click to switch units"}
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
                {data.comparison && <p className="notice">
                  Previous period:{" "}
                  {data.comparison.play_delta === null
                    ? "Comparison unavailable until both periods are scanned"
                    : `${data.comparison.play_delta >= 0 ? "+" : ""}${data.comparison.play_delta} plays`}
                  {data.comparison.play_delta_pct !== null
                    ? ` (${data.comparison.play_delta_pct}%)`
                    : ""}
                </p>}
                <div className="overview-middle">
                  <section className="panel week-panel">
                    <div className="section-heading">
                      <div>
                        <span className="eyebrow">
                          THE RHYTHM OF YOUR LISTENING
                        </span>
                        <h2>A week, accounted for.</h2>
                        <p>
                          {label(chartStart)} – {label(shift(chartEnd, -1))}
                        </p>
                      </div>
                      <div className="week-nav">
                        <button
                          aria-label="Previous week"
                          disabled={!days || chartStart <= start}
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
                  <section className="panel rotation-panel">
                    <div className="section-heading"><div><h2>In rotation</h2></div></div>
                    {data.rankings.artists.length ? (
                      data.rankings.artists.slice(0, 6).map((a, i) => (
                        <div className="rotation-row" key={a.artist}>
                          <span className="rank-number">{i + 1}</span>
                          {editableArtwork("artist", a.artist, a.artist)}
                          <span className="rotation-name">
                            <strong>{a.artist}</strong>
                          </span>
                          <span className="rank-count">{fmt(a.plays)} plays</span>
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
                        {localTimestamp(row.played_at, zone)}
                      </time>
                      {row.album
                        ? editableArtwork("album", row.album, row.id)
                        : <ArtworkImage title={row.title} />}
                      <span>
                        <strong>{row.title}</strong>
                        <small>{row.artists.join(" · ")}</small>
                      </span>
                      <span>{row.album || "Album not supplied"}</span>
                      <small>
                        {(() => {
                          const seconds = row.duration_seconds ?? row.track_length_seconds;
                          if (seconds == null) return "Duration unavailable";
                          return `${row.duration_seconds === null ? "≈" : ""}${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
                        })()}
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
            {historyError && (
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
                const nodes = atlasNodes,
                  edges = connections(rows),
                  active = activeArtist,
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
                      represent shared artist credits in imported listens.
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
                          {active && editableArtwork("artist", active.name, active.name, true)}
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
                  A date shows its most-played album when Maloja supplies an album.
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
                      {periodActivity?.days.map((day) => {
                        const album = calendarAlbums.get(day.date);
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
                              <ArtworkImage title={album.title} item={artwork.batch.albums[album.listenID]} />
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
                        const album = calendarAlbums.get(selected);
                        return (
                          <>
                            <h2>{label(selected)}</h2>
                            {album ? (
                              <>
                                {editableArtwork("album", album.title, album.listenID, true)}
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
      </footer>
      {detail && rows && (
        <Details
          day={detail}
          rows={rows}
          zone={zone}
          status={
            days?.find((d) => d.date === detail)?.scan_status || "partial"
          }
          onClose={() => setDetail(null)}
          unit={unit}
        />
      )}
      {editingArtwork && currentArtwork && (
        <Dialog title={`Artwork for ${editingArtwork.title}`} onClose={() => setEditingArtwork(null)}>
          <ArtworkEditor title={editingArtwork.title} kind={editingArtwork.kind}
            item={currentArtwork} sourceID={settings.source_id}
            onSaved={() => { setEditingArtwork(null); artwork.refresh(); }} />
        </Dialog>
      )}
    </>
  );
}
