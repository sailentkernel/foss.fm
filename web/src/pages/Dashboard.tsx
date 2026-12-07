import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import type { AccountProps } from "../App";
import { allListens, get, send } from "../api/client";
import type { Activity, AlbumSummary, CatalogAlbums, CatalogArtists, Comparison, Listen, Overview, Rankings, Settings, HistoryStatus, SettingsInput } from "../api/client";
import { AccountSettings, ListenerProfile } from "../components/Account";
import { ArtworkEditor, ArtworkImage, PhotoCredit, useArtwork } from "../components/Artwork";
import { ErrorPage } from "../components/ErrorPage";
import { ArtistList, Details, Dialog, missingTime } from "../components/Details";
import {
  AlbumCollection, ArtistCards, ArtistLinks, CoverageKey, DailyChart, EmptyState, ListenTable, SearchBox, SectionHeading, TrackRanks,
  albumLink, artistLink, fmt, historyLink,
} from "../components/Listening";
import { SearchResults, searchKinds } from "../components/LibrarySearch";
import type { SearchKind } from "../components/LibrarySearch";
import { AppearancePreferences, ArtworkPreferences, keep, NavigationPreferences, stored } from "../components/Preferences";
import type { AppearanceSettings } from "../components/Preferences";
import { PreferencesMenu } from "../components/PreferencesMenu";
import { ProfilePrivacy } from "../components/ProfilePrivacy";
import { People, PublicProfileResults } from "../components/People";
import { Icon, PageHeading, Shell } from "../components/Shell";
import { NavidromeSettings } from "../components/NavidromeSettings";
import { HistoryImportForm } from "../components/HistoryImport";
import { HistoryExport, ListenEditor } from "../components/HistoryManagement";
import { albumKey, albums, artistPlayCounts, artists, calendarLabel, coverageLabels, dailyTopArtists, duration, label, listeningTime, localDay, playCount, segments, shift, topAlbum, topAlbumsByArtist, validZone } from "../model";
import { useCatalog } from "./useCatalog";
import { useMusicProfile } from "./useMusicProfile";
import { useHistory } from "./useHistory";
import { ArtistMap } from "../labs/ArtistMap";
import { ArtistBubbles } from "../labs/ArtistBubbles";
import { ArtistWall, WallPoster } from "../labs/ArtistWall";
import { Velocity, velocityPresetsLabels } from "../labs/Velocity";
import { albums as labAlbums, labArtistTotals, monthsBefore, observedStreak, rankLabArtists } from "../labs/model";
import { defaultPeriod, labDefinitions, useLabsPreferences } from "../labs/preferences";
import type { Period } from "../labs/preferences";
import { ListenerHeader } from "../components/ListenerHeader";

const Labs = lazy(() => import("../labs/Labs"));

const pages = {
  overview: "Overview", history: "Listening history", artists: "Artists", albums: "Albums",
  calendar: "Listening calendar", labs: "Labs", settings: "Preferences", search: "Search",
  artist: "Artist", album: "Album", track: "Song", other: "Other artists",
  profile: "View profile", "edit-profile": "Edit profile", people: "People",
} as const;
type Page = keyof typeof pages;
const emptyListens: Listen[] = [];
type Edit = { kind: "album" | "artist"; title: string; reference: string };

function readRoute() {
  const [hash, query = ""] = location.hash.slice(1).split("?", 2);
  const [section, experiment = "", ...extra] = (hash === "atlas" ? "labs/atlas" : hash).split("/");
  const page = section === "labs" && !extra.length && (!experiment || Object.hasOwn(labDefinitions, experiment)) ? "labs"
    : Object.hasOwn(pages, hash) && hash !== "labs" ? hash as Page
    : !hash || hash === "main" || hash === "login" || hash === "register" ? "overview" : "missing";
  return { page, experiment: page === "labs" ? experiment : "", params: new URLSearchParams(query) } as const;
}

function rangeLabel(start: string, end: string) {
  const last = shift(end, -1);
  return start.slice(0, 7) === last.slice(0, 7)
    ? `${Number(start.slice(-2)) === Number(last.slice(-2)) ? "" : Number(start.slice(-2)) + "–"}${calendarLabel(last, { day: "numeric", month: "long", year: "numeric" })}`
    : `${label(start, start.slice(0, 4) !== last.slice(0, 4))} – ${label(last, true)}`;
}

function routeDate(value: string | null) {
  if (!value || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return null;
  return Number.isFinite(Date.parse(value)) && shift(value, 0) === value ? value : null;
}

function shiftMonth(month: string, offset: number) {
  const date = new Date(month + "-01T12:00:00Z");
  date.setUTCMonth(date.getUTCMonth() + offset);
  return date.toISOString().slice(0, 7);
}

function useCollection(filter: Record<string, string> | null, revision: number | undefined, reload: number, includePlayIDs = false) {
  const key = filter ? JSON.stringify(includePlayIDs ? filter : { ...filter, mode: "references" }) : "";
  const completed = useRef<{ key: string; revision?: number; reload: number; rows: Listen[] }>(null);
  const [result, setResult] = useState<{ key: string; rows?: Listen[]; error?: string }>({ key: "" });
  const [progress, setProgress] = useState(0);
  useEffect(() => {
    if (!key) return;
    const cached = completed.current;
    if (cached?.key === key && cached.revision === revision && cached.reload === reload) {
      setResult({ key, rows: cached.rows });
      return;
    }
    const abort = new AbortController();
    setProgress(0);
    setResult((previous) => previous.key === key ? { ...previous, error: undefined } : { key });
    allListens(JSON.parse(key), abort.signal, setProgress).then((rows) => {
      if (!abort.signal.aborted) {
        completed.current = { key, revision, reload, rows };
        setResult({ key, rows });
      }
    }).catch((error: Error) => {
      if (!abort.signal.aborted) setResult((previous) => ({ ...previous, key, error: error.message }));
    });
    return () => abort.abort();
  }, [key, revision, reload]);
  return result.key === key && key ? { rows: result.rows, error: result.error, progress } : { progress: 0 };
}

export default function Dashboard({ settings, onSaved, historyStatus, historyError, refreshHistory, profile, onProfile, onSignOut, appearance }: AccountProps & {
  settings: Settings;
  onSaved: (value: Settings) => void;
  historyStatus: HistoryStatus | null;
  historyError: string;
  refreshHistory: () => void;
  appearance: AppearanceSettings;
}) {
  const [{ page, params, experiment }, setRoute] = useState(readRoute);
  const studio = appearance.value.interfaceStyle === "studio";
  const preferenceKey = "viewer:" + profile.username + ":";
  const [labPreferences, changeLabs] = useLabsPreferences(preferenceKey + "labs");
  const isLabs = page === "labs";
  const [libraryPeriod, setLibraryPeriod] = useState(defaultPeriod);
  const period = isLabs ? labPreferences.period : libraryPeriod;
  const { preset, offset: periodOffset, from: customStart, until: customEnd } = period;
  const [unit, setUnit] = useState(() => stored(preferenceKey + "time-unit", "hours"));
  const [zone, setZone] = useState(settings.timezone);
  const today = localDay(new Date().toISOString(), zone);
  const [weekOffset, setWeekOffset] = useState(0);
  const [month, setMonth] = useState(today.slice(0, 7));
  const [quiltOrder, setQuiltOrder] = useState<"plays" | "recent">("plays");
  const [day, setDay] = useState<string | null>(null);
  const [detail, setDetail] = useState<string | null>(null);
  const [selectedArtist, setSelectedArtist] = useState<string>();
  const [editingArtwork, setEditingArtwork] = useState<Edit | null>(null);
  const [editingListen, setEditingListen] = useState<Listen | null>(null);
  const [listenNotice, setListenNotice] = useState("");
  const [zoneDraft, setZoneDraft] = useState(zone);
  const [dateError, setDateError] = useState("");
  const [limit, setLimit] = useState(24);
  const [reload, setReload] = useState(0);
  const searchRef = useRef<HTMLInputElement>(null);

  const ready = !!historyStatus?.coverage.covered_from;
  const revision = historyStatus?.data_revision;
  const importedStart = historyStatus?.coverage.covered_from ? localDay(historyStatus.coverage.covered_from, zone) : today;
  const importedEnd = historyStatus?.coverage.covered_to
    ? shift(localDay(new Date(Date.parse(historyStatus.coverage.covered_to) - 1000).toISOString(), zone), 1)
    : shift(today, 1);
  const lifetime = preset === "lifetime";
  const periodMonth = shiftMonth(today.slice(0, 7), -periodOffset);
  const weekEnd = shift(today, 1 - periodOffset * 7);
  const start = lifetime ? importedStart : preset === "custom" ? customStart : preset === "month"
    ? periodMonth + "-01" : preset === "year" ? today.slice(0, 4) + "-01-01" : shift(weekEnd, -7);
  const end = lifetime ? importedEnd : preset === "custom" ? customEnd : preset === "month" && periodOffset > 0
    ? shiftMonth(periodMonth, 1) + "-01" : preset === "week" ? weekEnd : shift(today, 1);
  const validDates = /^\d{4}-\d{2}-\d{2}$/.test(start) && /^\d{4}-\d{2}-\d{2}$/.test(end) && start < end &&
    (lifetime || (Date.parse(end) - Date.parse(start)) / 86400000 <= 366);
  const filters = { start_date: start, end_date: end, timezone: zone };
  const monthStart = month + "-01";
  const monthEnd = shiftMonth(month, 1) + "-01";
  const monthLabel = calendarLabel(monthStart, { month: "long", year: "numeric" });
  const isAtlas = isLabs && experiment === "atlas";
  const isLabActivity = isLabs && experiment === "activity";
  const isVelocity = isLabs && experiment === "velocity";
  const isLabGrid = isLabs && experiment === "pixels";
  const isQuilt = isLabs && experiment === "quilt";
  const isGallery = isLabs && !experiment && !studio;
  const isWall = isLabs && experiment === "wall";
  const isBubbles = isLabs && experiment === "bubbles";
  const labMonth = labPreferences.gridMonth || today.slice(0, 7);
  const { activityMonths, wall, map: mapPreferences } = labPreferences;
  const labEnd = shift(today, 1);
  const labRange = isLabActivity ? { start_date: monthsBefore(labEnd, activityMonths), end_date: labEnd }
    : isLabGrid ? { start_date: labMonth + "-01", end_date: shiftMonth(labMonth, 1) + "-01" }
    : { start_date: start, end_date: end };
  const isProfile = page === "artist" || page === "album" || page === "track";
  const showPeriod = !["calendar", "search", "other"].includes(page) && !isLabActivity && !isLabGrid && !isVelocity;
  const isListenerProfile = page === "profile" || page === "edit-profile";
  const isOther = page === "other";
  const outsideStart = isOther ? routeDate(params.get("from")) : null;
  const outsideEnd = isOther ? routeDate(params.get("to")) : null;
  const excludedArtists = params.getAll("exclude").slice(0, 4);
  const outsideWindow = outsideStart && outsideEnd && outsideStart < outsideEnd &&
    (Date.parse(outsideEnd) - Date.parse(outsideStart)) / 86400000 <= 31
    ? { start_date: outsideStart, end_date: outsideEnd, timezone: zone } : null;
  const scopedArtist = params.get(page === "artist" ? "name" : "artist") || "";
  const scopedAlbum = params.get(page === "album" ? "key" : "album") || "";
  const scopedTrack = params.get(page === "track" ? "key" : "track") || "";
  const scopedTitle = params.get("title") || "";
  const scopedHistory = page === "history" && !!(scopedArtist || scopedAlbum || scopedTrack);
  const query = Array.from(params.get("q") ?? "").slice(0, 100).join("");
  const requestedCategory = params.get("kind");
  const category = requestedCategory === "profiles" ? "profiles"
    : requestedCategory && Object.hasOwn(searchKinds, requestedCategory) ? requestedCategory as SearchKind : "all";
  const sort = params.get("sort") === "name" ? "name" : "plays";
  const maxWeekOffset = validDates ? Math.floor((Date.parse(end) - Date.parse(start) - 1) / 604800000) : 0;
  const chartEnd = validDates ? shift(end, -Math.min(weekOffset, maxWeekOffset) * 7) : today;
  const chartStart = preset === "month" ? start : validDates ? [start, shift(chartEnd, -7)].sort()[1] : today;
  const periodLabel = validDates ? rangeLabel(start, end) : "Select a valid date range";
  const hasWindow = ready && validDates;

  useEffect(() => {
    function change() {
      const route = readRoute();
      setRoute(route);
      if (document.scrollingElement) document.scrollingElement.scrollTop = 0;
      setDay(null);
      setDetail(null);
      setEditingArtwork(null);
      setEditingListen(null);
      setListenNotice("");
      setQuiltOrder("plays");
      setLimit(24);
    }
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    document.title = `${page === "missing" ? "Page not found" : isLabs && experiment ? labDefinitions[experiment].name : pages[page]} — foss.fm`;
  }, [page, experiment, isLabs]);
  useEffect(() => { keep(preferenceKey + "time-unit", unit); }, [preferenceKey, unit]);
  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (document.querySelector("dialog[open]")) return;
      const target = event.target;
      const inField = target instanceof HTMLElement && (target.matches("input, textarea, select") || target.isContentEditable);
      if ((event.key === "/" && !inField && !event.altKey && !event.ctrlKey && !event.metaKey) ||
          (event.key.toLowerCase() === "k" && (event.ctrlKey || event.metaKey))) {
        event.preventDefault();
        if (location.hash.startsWith("#search") && searchRef.current) searchRef.current.focus();
        else location.hash = "search";
      }
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, []);
  useEffect(() => {
    if (page === "search") searchRef.current?.focus();
  }, [page, ready]);

  function updateParam(name: string, value: string) {
    const updated = new URLSearchParams(params);
    if (value) updated.set(name, value);
    else updated.delete(name);
    history.replaceState(null, "", "#" + page + (updated.size ? "?" + updated : ""));
    setRoute(readRoute());
    setLimit(24);
  }

  const statsKey = hasWindow && page === "overview" ? JSON.stringify(filters) : "";
  const [stats, setStats] = useState<{ key: string; overview?: Overview; rankings?: Rankings; comparison?: Comparison | null; error?: string }>();
  useEffect(() => {
    if (!statsKey) return;
    const abort = new AbortController();
    const filters = JSON.parse(statsKey);
    setStats((previous) => previous?.key === statsKey
      ? { ...previous, error: undefined, comparison: lifetime ? null : previous.comparison } : undefined);
    function merge(update: { overview?: Overview; rankings?: Rankings; comparison?: Comparison; error?: string }) {
      if (!abort.signal.aborted) setStats(previous => ({ ...(previous?.key === statsKey ? previous : {}), key: statsKey, ...update }));
    }
    const fail = (error: Error) => merge({ error: error.message });
    void get<Overview>("stats/overview", filters, abort.signal).then(overview => merge({ overview })).catch(fail);
    void get<Rankings>("stats/rankings", { ...filters, limit: 5 }, abort.signal).then(rankings => merge({ rankings })).catch(fail);
    if (!lifetime) void get<Comparison>("stats/comparison", filters, abort.signal).then(comparison => merge({ comparison })).catch(fail);
    return () => abort.abort();
  }, [statsKey, revision, reload, lifetime]);
  const summary = stats?.key === statsKey ? stats?.overview?.totals : undefined;
  const rankings = stats?.key === statsKey ? stats?.rankings?.artists ?? [] : [];
  const statsError = stats?.key === statsKey ? stats?.error : undefined;
  const comparison = stats?.key === statsKey ? stats?.comparison : undefined;

  const activityFilter = ready && (isLabActivity || isLabGrid || page === "calendar" || page === "overview" && validDates)
    ? isLabActivity || isLabGrid ? { ...labRange, timezone: zone }
      : { start_date: page === "calendar" ? monthStart : chartStart, end_date: page === "calendar" ? monthEnd : chartEnd, timezone: zone } : null;
  const activityKey = activityFilter ? JSON.stringify(activityFilter) : "";
  const [activityState, setActivity] = useState<{ key: string; result?: Activity; error?: string }>();
  useEffect(() => {
    if (!activityKey) return;
    const abort = new AbortController();
    setActivity((previous) => previous?.key === activityKey ? { ...previous, error: undefined } : undefined);
    get<Activity>("stats/activity", JSON.parse(activityKey), abort.signal).then((result) => {
      if (!abort.signal.aborted) setActivity({ key: activityKey, result });
    }).catch((error: Error) => {
      if (!abort.signal.aborted) setActivity({ key: activityKey, error: error.message });
    });
    return () => abort.abort();
  }, [activityKey, revision, reload]);
  const activity = activityState?.key === activityKey ? activityState?.result : undefined;
  const activityError = activityState?.key === activityKey ? activityState?.error : undefined;

  const overviewStreakStart = monthsBefore(labEnd, 12);
  const showOverviewStreak = ready && page === "overview";
  const [overviewStreak, setOverviewStreak] = useState<{ end: string; zone: string; days: number }>();
  useEffect(() => {
    if (!showOverviewStreak) return;
    const abort = new AbortController();
    get<Activity>("stats/activity", { start_date: overviewStreakStart, end_date: labEnd, timezone: zone }, abort.signal)
      .then(result => {
        if (!abort.signal.aborted) setOverviewStreak({ end: labEnd, zone, days: observedStreak(result.days).current });
      }).catch(() => { /* A streak lookup failure should not block Overview. */ });
    return () => abort.abort();
  }, [showOverviewStreak, overviewStreakStart, labEnd, zone, revision, reload]);
  const overviewStreakDays = overviewStreak?.end === labEnd && overviewStreak.zone === zone ? overviewStreak.days : undefined;

  const scope = {
    ...(scopedArtist ? { artist: scopedArtist } : {}),
    ...(scopedAlbum ? { album: scopedAlbum } : {}),
    ...(scopedTrack ? { track: scopedTrack } : {}),
  };
  const collectionFilter = !ready || isLabActivity ? null
    : activityFilter ?? outsideWindow ?? (hasWindow && (isAtlas || isGallery) ? { ...labRange, timezone: zone } : null);
  const albumCatalog = useCatalog<CatalogAlbums>("albums", hasWindow && (page === "albums" || isQuilt) ? {
    ...filters, ...(isQuilt ? { ...labRange, sort: quiltOrder === "plays" ? "top" : "recent", limit: 6 } : {}),
  } : null, revision, reload);
  const artistCatalog = useCatalog<CatalogArtists>("artists", hasWindow && (page === "artists" || isWall || isBubbles) ? {
    ...filters,
    ...(isWall ? { ...labRange, sort: wall.sort, limit: wall.count, covers: String(!studio && wall.artwork !== "photo") }
      : isBubbles ? { ...labRange, sort: labPreferences.bubbles, limit: 12, positive_only: "true" }
      : { covers: String(!studio) }),
  } : null, revision, reload);
  const { rows, error: rowsError, progress } = useCollection(collectionFilter, revision, reload, isOther);
  const singleDay = useCollection(isLabActivity && detail
    ? { start_date: detail, end_date: shift(detail, 1), timezone: zone } : null, revision, reload);
  const detailRows = isLabActivity ? singleDay.rows : rows;
  const musicFilter = isProfile && ready && Object.keys(scope).length
    ? { ...(validDates ? filters : { timezone: zone, start_date: today, end_date: shift(today, 1) }), ...scope }
    : null;
  const music = useMusicProfile(musicFilter, revision, reload);
  const musicProfile = music.profile;
  const byDay = useMemo(() => {
    const result = new Map<string, Listen[]>();
    if (!activityKey) return result;
    for (const row of rows ?? []) {
      const key = localDay(row.played_at, zone);
      const group = result.get(key) ?? [];
      group.push(row);
      result.set(key, group);
    }
    return result;
  }, [rows, activityKey, zone]);
  const topByDay = useMemo(() => page === "calendar" || isLabActivity || isLabGrid
    ? new Map([...byDay].map(([date, rows]) => [date, topAlbum(rows)])) : new Map<string, ReturnType<typeof topAlbum>>(), [byDay, page, isLabActivity, isLabGrid]);
  const pickedDay = detail ?? day;
  const dayAlbum = useMemo(() => isLabActivity && detailRows ? topAlbum(detailRows)
    : pickedDay ? topByDay.get(pickedDay) : undefined, [isLabActivity, detailRows, pickedDay, topByDay]);
  const chartParts = useMemo(() => new Map(page === "overview" && activity ? activity.days.map(({ date }) => {
    const rows = byDay.get(date) ?? emptyListens;
    const names = dailyTopArtists(rows);
    return [date, { names, segments: segments(rows, names) }] as const;
  }) : []), [page, activity, byDay]);

  const recentFilter = day ? { start_date: day, end_date: shift(day, 1), timezone: zone } : filters;
  const feedQuery = hasWindow && page === "overview" ? recentFilter
    : hasWindow && page === "history" ? { ...filters, ...scope, q: query } : null;
  const feed = useHistory(feedQuery, page === "overview" ? 5 : 20, revision);
  const otherRows = useMemo(() => isOther ? (rows ?? []).filter((row) =>
    !row.artists.some((artist) => excludedArtists.includes(artist))) : [], [isOther, rows, params]);
  const otherArtists = useMemo(() => isOther ? artists(otherRows) : [], [isOther, otherRows]);
  const feedRows = feed.page?.items ?? emptyListens;
  const atlasNodes = useMemo(() => isAtlas && rows ? artistPlayCounts(rows).slice(0, mapPreferences.count) : [], [isAtlas, rows, mapPreferences.count]);
  const activeArtist = atlasNodes.find((artist) => artist.name === selectedArtist) ?? atlasNodes[0];
  const labRecords = useMemo(() => isGallery ? labAlbums(rows ?? []).slice(0, 6)
    : isQuilt ? (albumCatalog.page?.items ?? []).map(album => ({
      key: album.key, title: album.title, credits: album.artists, reference: album.listen_id,
    })) : [], [isGallery, isQuilt, rows, albumCatalog.page]);
  const galleryArtists = useMemo(() => {
    if (!isGallery || !rows) return [];
    const ranked = rankLabArtists(labArtistTotals(rows), wall.sort).slice(0, 3);
    const covers = wall.artwork !== "photo" ? topAlbumsByArtist(rows) : undefined;
    return ranked.map(artist => ({ ...artist, cover: covers?.get(artist.name) ?? null }));
  }, [isGallery, rows, wall.sort, wall.artwork]);
  const wallArtists = isWall ? (artistCatalog.page?.items ?? []).map(artist => ({
    ...artist, recent: Date.parse(artist.recent), cover: artist.cover ? displayAlbum(artist.cover) : null,
  })) : galleryArtists;
  const bubblePage = isBubbles ? artistCatalog.page : undefined;

  const shelf = useMemo(() => page === "overview" ? albums(rows ?? []).slice(0, 5) : [], [page, rows]);
  const bannerAlbums = page === "overview" && stats?.key === statsKey ? (stats.rankings?.albums ?? []).map(album => ({
    key: JSON.stringify(album.release_mbid ? [album.release_mbid] : [album.title, album.artists]),
    title: album.title, artists: album.artists, plays: album.plays, listenID: album.listen_id,
  })) : [];
  const profileAlbums = useMemo(() => (musicProfile?.albums ?? []).map(album => ({
    key: album.key, title: album.title, artists: album.artists, plays: validDates ? album.plays : 0, listenID: album.listen_id,
  })), [musicProfile, validDates]);
  const labError = rowsError || activityError || (isQuilt ? albumCatalog.error : isWall || isBubbles ? artistCatalog.error : undefined);
  const trackList = validDates ? musicProfile?.tracks ?? [] : [];
  const profileRecent = validDates ? musicProfile?.recent ?? emptyListens : emptyListens;
  const displayedAlbums = isProfile ? profileAlbums : page === "albums" ? albumCatalog.page?.items.map(displayAlbum) ?? [] : [];
  const displayedArtists = page === "artists" ? (artistCatalog.page?.items ?? []).map(artist => ({
    ...artist, cover: artist.cover ? displayAlbum(artist.cover) : null,
  })) : [];
  const latest = musicProfile?.latest;
  const heroAlbum = page === "track" ? profileAlbums[0] : page === "album" && latest?.album ? {
    title: latest.album, listenID: latest.id, artists: latest.album_artists ?? latest.artists, key: albumKey(latest),
  } : undefined;

  const albumIDs = [...new Set([
    ...shelf.map((album) => album.listenID), ...displayedAlbums.map((album) => album.listenID),
    ...displayedArtists.flatMap(({ cover }) => cover ? [cover.listenID] : []),
    ...wallArtists.flatMap(({ cover }) => cover ? [cover.listenID] : []),
    ...feedRows.filter((row) => row.album).map((row) => row.id),
    ...trackList.slice(0, limit).filter(({ row }) => row.album).map(({ row }) => row.id),
    ...(detail ? (isLabActivity ? detailRows ?? [] : byDay.get(detail) ?? []).slice(0, 8) : profileRecent).filter((row) => row.album).map((row) => row.id),
    ...otherRows.slice(0, limit).filter((row) => row.album).map((row) => row.id),
    ...(dayAlbum ? [dayAlbum.listenID] : []),
    ...Array.from(topByDay.values()).flatMap((album) => album ? [album.listenID] : []),
    ...(heroAlbum ? [heroAlbum.listenID] : []),
    ...bannerAlbums.map(album => album.listenID),
    ...labRecords.map(album => album.reference),
  ])];
  const artistNames = [...new Set([
    ...rankings.map((artist) => artist.artist),
    ...displayedArtists.map(artist => artist.name),
    ...otherArtists.slice(0, limit).map((artist) => artist.name),
    ...(activeArtist ? [activeArtist.name] : []), ...(page === "artist" && scopedArtist ? [scopedArtist] : []),
    ...(bubblePage?.items.map(artist => artist.name) ?? []),
    ...(wall.artwork !== "album" ? wallArtists.map(artist => artist.name) : []),
  ])];
  const artwork = useArtwork(settings.source_id, settings.online_artwork, albumIDs, artistNames, revision);
  const currentArtwork = editingArtwork
    ? artwork.batch[editingArtwork.kind === "album" ? "albums" : "artists"][editingArtwork.reference] : undefined;

  function editableArtwork(kind: Edit["kind"], title: string, reference: string, large = false) {
    if (studio) return null;
    const item = artwork.batch[kind === "album" ? "albums" : "artists"][reference];
    const image = <ArtworkImage title={title} kind={kind} item={item} large={large} />;
    return <div className="editable-artwork">
      {item ? <button className="artwork-button sleeve" aria-label={`Edit artwork for ${title}`}
        onClick={() => setEditingArtwork({ kind, title, reference })}>{image}</button> : <span className="sleeve">{image}</span>}
      {kind === "artist" && <PhotoCredit item={item} />}
    </div>;
  }

  function clearDay() {
    setDay(null);
    setDetail(null);
  }
  function changeDatePeriod(patch: Partial<Period>) {
    if (isLabs) changeLabs({ period: { ...period, ...patch } });
    else setLibraryPeriod(previous => ({ ...previous, ...patch }));
  }
  function choosePreset(value: Period["preset"]) {
    changeDatePeriod({ preset: value, offset: 0, ...(value === "custom"
      ? { from: lifetime ? shift(importedEnd, -7) : start, until: lifetime ? importedEnd : end } : {}) });
    if (!isLabs) setWeekOffset(0);
    clearDay();
  }
  function changePeriod(delta: number) {
    clearDay();
    changeDatePeriod({ offset: Math.max(0, periodOffset + delta) });
  }
  function applyZone(event: React.FormEvent) {
    event.preventDefault();
    const next = zoneDraft.trim();
    if (validZone(next)) {
      setZone(next);
      setDateError("");
      clearDay();
    } else setDateError("Enter an IANA timezone, UTC, or a fixed offset such as +02:00.");
  }
  function timeZoneForm(custom = false) {
    return <form className="custom-dates" onSubmit={applyZone}>
      {custom && <>
        <label>From (inclusive)<input type="date" required value={start} onChange={(event) => {
          changeDatePeriod({ from: event.target.value }); if (!isLabs) setWeekOffset(0); clearDay();
        }} /></label>
        <label>To (exclusive)<input type="date" required value={end} onChange={(event) => {
          changeDatePeriod({ until: event.target.value }); if (!isLabs) setWeekOffset(0); clearDay();
        }} /></label>
      </>}
      <label>Display timezone<input value={zoneDraft} onChange={(event) => setZoneDraft(event.target.value)} /></label>
      <button className="settings-button">Apply timezone</button>
      {((custom && !validDates) || dateError) && <p role="alert">{dateError || "Choose 1–366 calendar days, with the end after the start."}</p>}
    </form>;
  }

  const retry = () => setReload((value) => value + 1);
  const settingsLink = <a className="nav-link preferences-link" href="#settings" aria-current={page === "settings" ? "page" : undefined}
    aria-label="Preferences"><Icon name="settings" /><span>Preferences</span></a>;
  const shellLinks = [
    { icon: "overview", label: "Overview", href: "#overview", active: page === "overview" || page === "other" },
    { icon: "history", label: "History", href: "#history", active: page === "history" },
    { icon: "artists", label: "Artists", href: "#artists", active: page === "artists" || page === "artist" },
    { icon: "albums", label: "Albums", href: "#albums", active: page === "albums" || page === "album" },
    { icon: "search", label: "Search", href: "#search", active: page === "search" || page === "track" || page === "people" },
    { icon: "calendar", label: "Calendar", href: "#calendar", active: page === "calendar" },
    { icon: "labs", label: "Labs", href: "#labs", active: isLabs },
  ] as const;

  const timeAction = "Show listening time in " + (unit === "hours" ? "minutes" : "hours");
  const toggleTime = () => setUnit(unit === "hours" ? "minutes" : "hours");
  const title = page === "artist" ? scopedArtist : page === "album" ? heroAlbum?.title ?? scopedTitle : page === "track" ? latest?.title ?? "Song" : page === "missing" ? "Page not found"
    : isLabs && experiment ? labDefinitions[experiment].name : pages[page];
  const canStepPeriod = preset === "week" || preset === "month";
  const periodControls = <div className="period-controls">
    {canStepPeriod && <div className="date-arrows">
      <button className="icon-button" aria-label="Previous period" disabled={start <= importedStart}
        onClick={() => changePeriod(1)}><Icon name="left" /></button>
      <button className="icon-button" aria-label="Next period" disabled={!periodOffset} onClick={() => changePeriod(-1)}><Icon name="right" /></button>
    </div>}
    <select aria-label="Timeframe" className="period-select timeframe-select" value={preset} onChange={(event) => choosePreset(event.target.value as Period["preset"])}>
      <option value="lifetime">Lifetime</option><option value="week">Last 7 days</option>
      <option value="month">This month</option><option value="year">This year</option><option value="custom">Custom dates</option>
    </select>
  </div>;
  const searchBox = (name: string, placeholder: string) => <SearchBox value={query} label={name}
    placeholder={placeholder} inputRef={page === "search" ? searchRef : undefined} onChange={(value) => updateParam("q", value)} />;
  const albumLayout = studio ? "table" : "library";
  const searchResults = (kind: SearchKind, compact = false) => <SearchResults key={kind} kind={kind} query={query}
    sort={compact ? "plays" : sort} compact={compact} sourceID={settings.source_id} online={settings.online_artwork}
    revision={revision} albumLayout={albumLayout} />;
  const profileHistory = page === "artist" ? { artist: scopedArtist }
    : page === "album" ? { album: scopedAlbum, title } : { track: scopedTrack, title };
  const listNotice = (message: string, action = retry) => <p className="notice" role="alert">{message} <button className="text-link" onClick={action}>Retry</button></p>;
  const catalog = page === "albums" ? albumCatalog : artistCatalog;
  const collectionStatus = rowsError ? listNotice(rowsError) : collectionFilter && !rows ? <p className="notice" role="status">
    Loading listening history…{progress > 0 && ` ${playCount(progress)} loaded.`}
  </p> : null;
  const feedStatus = feed.error ? listNotice(feed.error, feed.retry) :
    feed.busy && !feed.page ? <p className="notice" role="status">Loading listens…</p> : null;
  const table = (items: Listen[], editListen?: (row: Listen) => void) => <ListenTable rows={items} zone={zone}
    artwork={artwork.batch} editListen={editListen} edit={(row) =>
    setEditingArtwork({ kind: "album", title: row.album!, reference: row.id })} />;
  function otherLink(date: string, names: string[]) {
    const selection = new URLSearchParams({ from: date, to: shift(date, 1) });
    for (const name of names) selection.append("exclude", name);
    return "#other?" + selection;
  }
  const artistArt = (name: string) => <ArtworkImage kind="artist" title={name} item={artwork.batch.artists[name]} />;
  const artistCredit = (name: string) => <PhotoCredit item={artwork.batch.artists[name]} />;
  const labTime = (artist: { plays: number; seconds: number; known: number; estimated: number }) =>
    <span>{formatListeningTime(artist.plays, artist, unit)}</span>;

  return <Shell links={[...shellLinks]} layout={appearance.value.layout} navigationColors={appearance.navigationColors} season={appearance.season}
    pageClass={page + "-page"} footer={settingsLink}>
    {page === "settings" ? <>
      <PageHeading title="Preferences" />
      <PreferencesMenu section={params.get("section")} onSelect={section => updateParam("section", section)} isAdmin={profile.is_admin}
        panels={{
          navidrome: <NavidromeSettings receiverURL={settings.listenbrainz_url} />,
          appearance: <AppearancePreferences appearance={appearance} />,
          artwork: <ArtworkPreferences appearance={appearance} />,
          navigation: <NavigationPreferences appearance={appearance} />,
          history: <>
            <HistoryPreferences settings={settings} onSaved={next => {
              onSaved(next);
              setZone(next.timezone);
              setZoneDraft(next.timezone);
              setDateError("");
              clearDay();
            }} />
            <HistoryImportForm onImported={refreshHistory} account={profile.username} />
            <section className="settings-panel" aria-labelledby="export-history-heading">
              <h2 id="export-history-heading">Export listening history</h2>
              <HistoryExport />
            </section>
          </>,
          labs: <section className="preference-section" aria-labelledby="labs-preferences">
            <h2 id="labs-preferences">Labs</h2>
            <label className="lab-remember"><input id="labs-remember" type="checkbox" checked={labPreferences.remember}
              onChange={event => changeLabs({ remember: event.target.checked })} />Remember Labs choices</label>
            <p>Save timeframes and display choices in this browser.</p>
          </section>,
          profile: <ProfilePrivacy username={profile.username} />,
          account: <>
            <AccountSettings profile={profile} onSignOut={onSignOut} />
            {profile.is_admin && <a id="account-admin" className="settings-button" href="/admin">Open administration</a>}
          </>,
        }} />
    </> : isListenerProfile ? <ListenerProfile profile={profile} editing={page === "edit-profile"} onProfile={onProfile} season={appearance.season} />
    : page === "people" ? <People username={profile.username} params={params} zone={zone} />
    : page === "missing" ? <ErrorPage status={404} embedded /> : !ready && page !== "search" ? <>
      <PageHeading title={historyStatus ? "No listens yet" : "Listening history"} />
      <section className="import-panel" aria-label="Listening history">
        {historyError ? listNotice(historyError, refreshHistory) : historyStatus
          ? <p>Connect Navidrome or import a listening history file to get started.</p>
          : <p role="status">Loading listening history…</p>}
        <div className="settings-actions">
          <a className="text-link" href="#settings?section=navidrome">Open Preferences</a>
          <a className="text-link" href="#settings?section=history">Import listening history</a>
        </div>
      </section>
    </> : <>
      {page === "overview" ? <ListenerHeader profile={profile} period={periodLabel} albums={bannerAlbums}
        artwork={artwork.batch} streak={overviewStreakDays} season={appearance.season}>{periodControls}</ListenerHeader> : isProfile ? <header className="page-heading">
        <nav className="breadcrumb" aria-label="Breadcrumb">
          <a href="#overview">Overview</a><span>/</span><a href={page === "artist" ? "#artists" : page === "album" ? "#albums" : "#search"}>{page === "artist" ? "Artists" : page === "album" ? "Albums" : "Search"}</a>
          <span>/</span><span aria-current="page">{title}</span>
        </nav>
        {periodControls}
      </header> : <PageHeading title={title} subtitle={isLabActivity || isLabGrid || isVelocity ? labDefinitions[experiment].description
        : isLabs && validDates ? rangeLabel(labRange.start_date, labRange.end_date) : page === "calendar" || page === "search" ? undefined : isOther ? outsideWindow ? rangeLabel(outsideWindow.start_date, outsideWindow.end_date) : undefined : periodLabel}>
        {showPeriod && periodControls}
      </PageHeading>}
      {showPeriod && preset === "custom" && timeZoneForm(true)}
      {page === "overview" && historyError && <p className="notice" role="status">
        {historyError} <button className="text-link" onClick={refreshHistory}>Retry history update</button>
      </p>}
      {page === "overview" && <>
        {statsError && listNotice(statsError)}
        {!summary && hasWindow && !statsError && <p className="notice" role="status">Loading listening statistics…</p>}
        {summary && <OverviewSummary totals={summary} unit={unit} timeAction={timeAction} onToggleTime={toggleTime} />}
        <section className="overview-albums" data-compact={shelf.length < 3 || undefined}>
          <SectionHeading title="Recently played albums"><a className="text-link" href="#albums">View all albums</a></SectionHeading>
          {shelf.length ? <AlbumCollection albums={shelf} artwork={artwork.batch} layout={studio ? "table" : "shelf"} /> :
            rowsError ? listNotice(rowsError) : !rows ? <p className="notice" role="status">Loading albums…</p> :
              <EmptyState title="No albums in this period"><p>Albums appear here when they’re included in your listens.</p></EmptyState>}
        </section>
        <div className="overview-middle">
          <section className="week-panel">
            <SectionHeading title="Daily listening">
              <div className="chart-controls"><span>Plays</span>
                {maxWeekOffset > 0 && preset !== "month" && <>
                  <button className="icon-button" aria-label="Previous week" disabled={weekOffset >= maxWeekOffset}
                    onClick={() => { setWeekOffset((value) => value + 1); clearDay(); }}><Icon name="left" /></button>
                  <button className="icon-button" aria-label="Next week" disabled={!weekOffset}
                    onClick={() => { setWeekOffset((value) => value - 1); clearDay(); }}><Icon name="right" /></button>
                </>}
              </div>
            </SectionHeading>
            {(weekOffset > 0 || lifetime && maxWeekOffset > 0) && <p className="chart-range">{rangeLabel(chartStart, chartEnd)}</p>}
            {activityError ? listNotice(activityError) : rowsError ? listNotice(rowsError) : hasWindow && (!activity || !rows)
              ? <p role="status" className="notice">Loading daily listening…</p>
              : activity && rows && <DailyChart activity={activity} parts={chartParts} selected={day}
                select={(date) => setDay((previous) => previous === date ? null : date)} otherLink={otherLink} />}
            {comparison && <p className="chart-range">Previous period {comparison.play_delta === null
              ? "comparison unavailable outside the saved date range"
              : `${comparison.play_delta >= 0 ? "+" : ""}${playCount(comparison.play_delta)}${comparison.play_delta_pct === null ? "" : ` (${comparison.play_delta_pct}%)`}`}</p>}
          </section>
          <section className="rotation-panel">
            <SectionHeading title="Most played artists"><a className="text-link" href="#artists">View all</a></SectionHeading>
            {searchBox("Search listened artists", "Search listened artists")}
            {query.trim() ? searchResults("artists", true) :
              rankings.length ? <ArtistCards entries={rankings.map(({ artist, plays }) => ({
                name: artist, plays, cover: bannerAlbums.find(album => album.artists.includes(artist))
                  ?? shelf.find(album => album.artists.includes(artist)),
              }))} artwork={artwork.batch} list /> :
              summary && <EmptyState title="No artists in this period" />}
          </section>
        </div>
      </>}

      {page === "search" && <section className="feed-panel">
        <div className="search-toolbar">
          {searchBox("Search artists, albums, songs and profiles", "Search artists, albums, songs and profiles")}
          {category !== "profiles" && <label>Sort by
            <select className="period-select" value={sort} onChange={(event) => updateParam("sort", event.target.value)}>
              <option value="plays">Most played</option><option value="name">Name (A–Z)</option>
            </select>
          </label>}
        </div>
        <div className="search-filters" role="group" aria-label="Result type">
          <button aria-pressed={category === "all"} onClick={() => updateParam("kind", "")}>All</button>
          {Object.entries(searchKinds).map(([kind, label]) => <button key={kind} aria-pressed={kind === category}
            onClick={() => updateParam("kind", kind)}>{label}</button>)}
          <button aria-pressed={category === "profiles"} onClick={() => updateParam("kind", "profiles")}>Profiles</button>
        </div>
        {query.trim() ? <>
          {(category === "all" || category === "profiles") && <PublicProfileResults query={query} />}
          {category !== "profiles" && (category === "all" ? Object.keys(searchKinds) as SearchKind[] : [category]).map(kind => searchResults(kind))}
        </> : <EmptyState title={category === "profiles" ? "Search public profiles" : "Search your library and public profiles"}>
          <p>{category === "profiles" ? "Enter the start of a username." : "Enter an artist, album, song or username."}</p>
        </EmptyState>}
      </section>}

      {(page === "overview" || page === "history") && <section className="feed-panel">
        <SectionHeading title={page === "overview" ? "Recently played" : scopedTitle || scopedArtist || "All tracks"}>
          {page === "history" && <div className="settings-actions">
            {searchBox("Search listening history", "Filter these plays")}
            {!scopedHistory && <a className="settings-button" href="#settings?section=history">Import listening history</a>}
          </div>}
        </SectionHeading>
        {page === "history" && feedQuery && <HistoryExport filters={feedQuery} />}
        {day && <div className="filter-message">
          <span>{label(day, true)}</span>
          <button className="text-link" onClick={() => setDetail(day)}>Day details</button>
          <button className="text-link" onClick={clearDay}>Clear day filter</button>
        </div>}
        {feedStatus}
        {page === "history" && listenNotice && <p className="notice" role="status">{listenNotice}</p>}
        {scopedHistory && <p className="filter-message"><span>Filtered history</span><a className="text-link" href={historyLink()}>Clear filter</a></p>}
        {feedRows.length ? table(feedRows, page === "history" ? setEditingListen : undefined) : feed.page && <EmptyState title="No matching plays">
          {query ? <button className="settings-button" onClick={() => updateParam("q", "")}>Clear search</button> : <p>Choose another listening period.</p>}
        </EmptyState>}
        {page === "overview" ? <div className="table-toolbar">
          {feedRows.length > 0 && <span>Showing {playCount(feedRows.length)}</span>}
          <a className="text-link" href={historyLink()}>View listening history</a>
        </div> : feed.page?.next_cursor &&
          <div className="table-toolbar"><span>Showing {playCount(feedRows.length)}</span>
            <button className="settings-button" disabled={feed.busy} onClick={feed.more}>
              {feed.busy ? "Loading…" : "Load more plays"}
            </button>
          </div>}
      </section>}

      {(page === "albums" || page === "artists") && <section>
        <SectionHeading title={page === "albums" ? "Albums in your library" : "Artists in your library"} />
        {catalog.error && listNotice(catalog.error)}
        {catalog.busy && !catalog.page && <p className="notice" role="status">Loading {page}…</p>}
        {catalog.page && (page === "artists" ? displayedArtists.length
          ? <ArtistCards entries={displayedArtists} artwork={artwork.batch} /> : <EmptyState title="No artists in this period" />
          : displayedAlbums.length ? <AlbumCollection albums={displayedAlbums} artwork={artwork.batch} layout={albumLayout} /> : <EmptyState title="No albums in this period" />)}
        {catalog.page?.next_offset != null &&
          <button className="settings-button load-more" disabled={catalog.busy} onClick={catalog.more}>
            {catalog.busy ? "Loading…" : "Load more"}
          </button>}
      </section>}

      {isProfile && <>
        {music.error ? listNotice(music.error) : musicFilter && !musicProfile ? <p className="notice" role="status">Loading profile…</p> : null}
        {(!Object.keys(scope).length || musicProfile) && (musicProfile?.first_played ? <>
          <section className={"profile-hero " + (page === "artist" ? "artist-profile" : "")}>
            {!studio && (page === "track" && !heroAlbum ?
              <div className="editable-artwork"><ArtworkImage title={title} large /></div> :
              editableArtwork(page === "artist" ? "artist" : "album", heroAlbum?.title ?? title, heroAlbum?.listenID ?? scopedArtist, true))}
            <div>
              <h1>{title}</h1>
              <p className="profile-meta">{page === "track" ? <ArtistLinks names={latest?.artists ?? []} /> :
                heroAlbum ? <ArtistLinks names={heroAlbum.artists} /> :
                `${fmt(musicProfile.album_count)} ${musicProfile.album_count === 1 ? "album" : "albums"} in your library`}</p>
              <p className="profile-period">Listening in {periodLabel}</p>
              <dl className="profile-stats">
                <div><dt>Plays</dt><dd><a href={historyLink(profileHistory)}>{fmt(validDates ? musicProfile.plays : 0)}</a></dd></div>
                <div><dt>Listening time</dt><dd><button className="time-value-toggle" aria-label={timeAction} onClick={toggleTime}>
                  {formatListeningTime(validDates ? musicProfile.plays : 0, musicProfile, unit)}
                </button></dd></div>
                <div><dt>First played</dt><dd>{label(localDay(musicProfile.first_played, zone), true)}</dd></div>
              </dl>
            </div>
          </section>
          <div className={page === "artist" ? "profile-columns" : ""}>
            {page !== "album" && <section><SectionHeading title="Albums" />
              {displayedAlbums.length ? <AlbumCollection albums={displayedAlbums} artwork={artwork.batch} layout={albumLayout} /> : <EmptyState title="No album metadata" />}
              {profileAlbums.length < musicProfile.album_count && <button className="settings-button load-more" disabled={music.loadingMore} onClick={music.loadMore}>{music.loadingMore ? "Loading…" : "Load more albums"}</button>}
            </section>}
            {page !== "track" && <section><SectionHeading title="Most played tracks"><span className="chart-range">{periodLabel}</span></SectionHeading>
              {trackList.length ? <TrackRanks entries={trackList} artwork={artwork.batch} /> : <EmptyState title="No plays in this period" />}
            </section>}
          </div>
          {profileRecent.length > 0 && <section className="profile-recent">
            <SectionHeading title="Recently played"><a className="text-link" href={historyLink(profileHistory)}>View listening history</a></SectionHeading>
            {table(profileRecent)}
          </section>}
        </> : <EmptyState title="Profile not found"><p>No imported plays match this profile.</p></EmptyState>)}
      </>}

      {isOther && <div className="other-breakdown">
        <nav className="breadcrumb" aria-label="Breadcrumb"><a href="#overview">Overview</a><span>/</span>
          <span aria-current="page">Other artists</span></nav>
        {outsideWindow ? collectionStatus : <EmptyState title="No date range selected"><a className="text-link" href="#overview">Back to overview</a></EmptyState>}
        {outsideWindow && rows && <>
          <p className="chart-range">Plays without a credit from the chart’s top artists.</p>
          <section className="stat-grid" aria-label="Other artist totals">
            <div className="stat"><strong>{fmt(otherRows.length)}</strong><span>Plays</span></div>
            <button className="stat" aria-label={timeAction} onClick={toggleTime}>
              <strong>{timeForRows(otherRows, unit)}</strong><span>Listening time</span>
            </button>
            <div className="stat"><strong>{fmt(otherArtists.length)}</strong><span>Artists</span></div>
          </section>
          {otherRows.length ? <>
            <SectionHeading title="Artists" />
            <ArtistCards entries={otherArtists.slice(0, limit)} artwork={artwork.batch} list />
            <div className="profile-recent"><SectionHeading title="Listening history" />
              {table(otherRows.slice(0, limit))}
            </div>
            {otherRows.length > limit && <button className="settings-button load-more" onClick={() => setLimit((value) => value + 24)}>Load more plays</button>}
          </> : <EmptyState title="No other artists in this selection"><a className="text-link" href="#overview">Back to overview</a></EmptyState>}
        </>}
      </div>}

      {isLabs && <Suspense fallback={<p className="notice" role="status">Loading Labs…</p>}>
        {!experiment && collectionStatus}
        <Labs key={experiment || "gallery"} experiment={experiment} rows={rows ?? emptyListens} records={labRecords} loaded={isQuilt ? !hasWindow || !!albumCatalog.page : isLabActivity ? !!activity : !!rows && (!isLabGrid || !!activity)}
          range={labRange} zone={zone} activity={activity ?? null} activityMonths={activityMonths}
          onActivityMonths={next => changeLabs({ activityMonths: next })}
          onDay={setDetail} month={labMonth} onMonthChange={gridMonth => changeLabs({ gridMonth })}
          quiltOrder={quiltOrder} onQuiltOrder={setQuiltOrder}
          error={labError ? listNotice(labError) : undefined}
          prefs={{ bg: appearance.colors.background, ink: appearance.colors.foreground, accent: appearance.colors.accent }}
          art={album => <ArtworkImage title={album.title} item={artwork.batch.albums[album.reference]} />}
          velocityPreviewRange={labPreferences.velocity.preset === "custom" && labPreferences.velocity.from && labPreferences.velocity.through
            ? rangeLabel(labPreferences.velocity.from, shift(labPreferences.velocity.through, 1))
            : velocityPresetsLabels[labPreferences.velocity.preset].toLowerCase()}
          wallPreview={<div className="experiment-wall artist-poster-wall" data-fit={wall.fit}>
            {wallArtists.map((artist, index) => <WallPoster key={artist.name} artist={artist} rank={index + 1}
              preferences={wall} artwork={artwork.batch} preview />)}
          </div>}
          wallPreviewCredits={wall.artwork !== "album" && <div className="experiment-credits">
            {wallArtists.map(({ name }) => <div key={name}>{artistCredit(name)}</div>)}
          </div>}
          bubbles={<ArtistBubbles artistArt={artistArt} artistCredit={artistCredit} time={labTime} page={bubblePage} pending={artistCatalog.busy}
            measure={labPreferences.bubbles} onMeasure={bubbles => changeLabs({ bubbles })} />}
          wall={<ArtistWall wallArtists={wallArtists} count={artistCatalog.page?.total_count ?? 0} pending={artistCatalog.busy} wallPreferences={wall} artwork={artwork.batch} zone={zone}
            onWallChange={patch => changeLabs({ wall: { ...wall, ...patch } })} time={labTime} />}
          velocity={<Velocity today={today} zone={zone} revision={revision} period={labPreferences.velocity}
            onPeriodChange={patch => changeLabs({ velocity: { ...labPreferences.velocity, ...patch } })} />}
          artistMap={<>
            {collectionStatus}
            {rows && (activeArtist ? <ArtistMap rows={rows} nodes={atlasNodes} active={activeArtist.name} onSelect={setSelectedArtist}
              sourceID={settings.source_id} storageKey={preferenceKey + "artist-genres:" + settings.source_id} preferences={mapPreferences}
              onMapChange={patch => changeLabs({ map: { ...mapPreferences, ...patch } })}
              tracks={<ArtistList rows={rows} names={[activeArtist.name]} selected={activeArtist.name} />}>
              <div className="genre-profile">
                {editableArtwork("artist", activeArtist.name, activeArtist.name)}
                <div><h2><a href={artistLink(activeArtist.name)}>{activeArtist.name}</a></h2>
                  <p>{playCount(activeArtist.plays)}</p></div>
              </div>
            </ArtistMap> : <EmptyState title="No imported artists in this timeframe" />)}
          </>} />
      </Suspense>}

      {page === "calendar" && <section className="calendar">
        <SectionHeading title={monthLabel}>
          <div className="date-arrows calendar-controls">
            <button className="icon-button" aria-label="Previous month" disabled={month <= "0001-01"} onClick={() => setMonth(shiftMonth(month, -1))}><Icon name="left" /></button>
            <input aria-label="Month" type="month" value={month} min="0001-01" max="9999-11"
              onChange={(event) => { if (/^\d{4}-\d{2}$/.test(event.target.value) && event.target.validity.valid) setMonth(event.target.value); }} />
            <button className="icon-button" aria-label="Next month" disabled={month >= "9999-11"} onClick={() => setMonth(shiftMonth(month, 1))}><Icon name="right" /></button>
          </div>
        </SectionHeading>
        {activityError ? listNotice(activityError) : collectionStatus}
        {activity && <div className="calendar-grid">
          {["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((weekday) => <span className="calendar-weekday" key={weekday}>{weekday}</span>)}
          {Array.from({ length: (new Date(monthStart + "T12:00:00Z").getUTCDay() + 6) % 7 }, (_, i) => <div className="blank-day" key={i} />)}
          {activity.days.map((date) => {
            const album = topByDay.get(date.date);
            const description = [label(date.date, true), date.plays === null ? coverageLabels.unscanned : playCount(date.plays),
              date.scan_status === "partial" ? coverageLabels.partial : null, album?.title].filter(Boolean).join(" · ");
            return <button key={date.date} className={"calendar-day" + (date.date === today ? " is-today" : "")}
              data-coverage={date.scan_status} disabled={date.scan_status === "unscanned" || !rows} onClick={() => setDetail(date.date)}
              title={description} aria-label={description}>
              <b>{Number(date.date.slice(-2))}</b>
              {album && <ArtworkImage title={album.title} item={artwork.batch.albums[album.listenID]} />}
              {date.plays !== null && <small>{playCount(date.plays)}</small>}
            </button>;
          })}
        </div>}
        {activity && <>
          <CoverageKey days={activity.days} />
          <p className="chart-range">Select a day to see its listening history.{!studio && " Covers show the most played album."}</p>
        </>}
      </section>}
    </>}

    {detail && isLabActivity && !detailRows && <Dialog title={label(detail, true)} onClose={() => setDetail(null)}>
      {singleDay.error ? listNotice(singleDay.error) : <p role="status">Loading this day’s listens…</p>}
    </Dialog>}
    {detail && detailRows && !editingArtwork && <Details day={detail} rows={detailRows} zone={zone}
      status={activity?.days.find((item) => item.date === detail)?.scan_status ?? "partial"} onClose={() => setDetail(null)} unit={unit} onToggleTime={toggleTime}>
      {dayAlbum && <div className="calendar-album">
        {editableArtwork("album", dayAlbum.title, dayAlbum.listenID)}
        <div><a href={albumLink(dayAlbum.key, dayAlbum.title)}>{dayAlbum.title}</a>
          <small><ArtistLinks names={dayAlbum.artists} /> · {playCount(dayAlbum.plays)}</small></div>
      </div>}
      {!!byDay.get(detail)?.length && <>{table((byDay.get(detail) ?? []).slice(0, 8))}</>}
    </Details>}
    {editingArtwork && currentArtwork && <Dialog title={`Artwork for ${editingArtwork.title}`} onClose={() => setEditingArtwork(null)}>
      <ArtworkEditor title={editingArtwork.title} kind={editingArtwork.kind} item={currentArtwork} sourceID={settings.source_id}
        onSaved={() => { setEditingArtwork(null); artwork.refresh(); }} />
    </Dialog>}
    {page === "history" && editingListen && <ListenEditor row={editingListen} onClose={() => setEditingListen(null)}
      onChanged={message => {
        setEditingListen(null);
        setListenNotice(message);
        feed.retry();
        refreshHistory();
      }} />}
  </Shell>;
}

function HistoryPreferences({ settings, onSaved }: { settings: Settings; onSaved: (next: Settings) => void }) {
  const [timezone, setTimezone] = useState(settings.timezone);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);

  async function save(event: React.FormEvent) {
    event.preventDefault();
    setError("");
    setSaved(false);
    setWorking(true);
    try {
      const input: SettingsInput = { timezone };
      const next = await send<Settings>("settings", "PUT", input);
      setTimezone(next.timezone);
      onSaved(next);
      setSaved(true);
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setWorking(false);
    }
  }

  return <section className="settings-panel" aria-labelledby="history-preferences">
    <h2 id="history-preferences">History settings</h2>
    <form className="source-form" onSubmit={save}>
      <label>Display timezone
        <input id="history-timezone" value={timezone} onChange={event => { setTimezone(event.target.value); setSaved(false); }} required disabled={working} />
        <small>Use UTC, an IANA timezone such as Europe/Helsinki, or an offset such as +02:00.</small>
      </label>
      <div className="settings-actions">
        <button className="settings-button" disabled={working}>{working ? "Saving…" : "Save history settings"}</button>
      </div>
      {saved && <p role="status">History settings saved.</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
    </form>
  </section>;
}

function OverviewSummary({ totals, unit, timeAction, onToggleTime }: {
  totals: Overview["totals"]; unit: string; timeAction: string; onToggleTime: () => void;
}) {
  const estimates = totals.plays_with_estimated_duration ?? 0;
  const missing = totals.plays_without_duration - estimates;
  const seconds = totals.known_duration_seconds + (totals.estimated_duration_seconds ?? 0);
  const hasTime = !totals.plays || totals.plays_with_duration > 0 || estimates > 0;
  const canSwitchUnits = hasTime && seconds >= 3600;
  const value = hasTime ? listeningTime(seconds, canSwitchUnits ? unit : "minutes") : "Unavailable";
  const time = estimates > 0 ? `≈ ${value}` : value;

  return <section className="overview-summary" aria-label="Listening summary">
    <a className="overview-metric" href={historyLink()}>
      <span className="overview-metric-label">Plays</span><strong>{fmt(totals.plays)}</strong>
    </a>
    <div className="overview-metric overview-duration">
      <div className="overview-metric-label">
        <span>Listening time</span>
        {(estimates > 0 || missing > 0) && <details className="overview-duration-details">
          <summary aria-label="Listening time details"><Icon name="info" /></summary>
          <div className="overview-duration-note">
            {estimates > 0 && <p>{fmt(estimates)} estimated from track length</p>}
            {missing > 0 && <p>{missingTime(missing)}</p>}
          </div>
        </details>}
      </div>
      {canSwitchUnits ? <button type="button" aria-label={`${time}. ${timeAction}`} title={timeAction} onClick={onToggleTime}>
        <strong>{time}</strong>
      </button> : <strong>{time}</strong>}
    </div>
    <a className="overview-metric" href="#artists">
      <span className="overview-metric-label">Artists</span><strong>{fmt(totals.unique_artists)}</strong>
    </a>
  </section>;
}

function displayAlbum(album: AlbumSummary) {
  return { key: album.key, title: album.title, artists: album.artists, plays: album.plays, listenID: album.listen_id };
}

function timeForRows(rows: Listen[], unit: string) {
  return formatListeningTime(rows.length, duration(rows), unit);
}

function formatListeningTime(plays: number, time: { known: number; estimated: number; seconds: number }, unit: string) {
  if (!plays) return listeningTime(0, unit);
  return time.known || time.estimated
    ? (time.estimated ? "≈ " : "") + listeningTime(time.seconds, unit)
    : "Unavailable";
}
