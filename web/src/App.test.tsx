// @vitest-environment jsdom
import { it, expect, vi, afterEach } from "vitest";
import {
  render,
  screen,
  fireEvent,
  cleanup,
  waitFor,
  within,
} from "@testing-library/react";
import { readFileSync } from "node:fs";
import { parse } from "yaml";
import { resolve } from "node:path";
import App from "./App";
import { albums, artistPlayCounts, artists, binary, connections, dailyTopArtists, duration, segments, topAlbum, topAlbumsByArtist } from "./model";
import type { Album } from "./model";
import { labArtistTotals, rankLabArtists } from "./labs/model";
import type { WallPreferences } from "./labs/preferences";
import type { Listen, Profile, Settings } from "./api/client";
// jsdom does not implement the native dialog methods.
if (!HTMLDialogElement.prototype.showModal) {
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () { this.open = false; };
}

const api = parse(
  readFileSync(resolve(process.cwd(), "../docs/openapi.yaml"), "utf8"),
);
const example = (path: string, key: string) =>
  api.paths["/api/v1/" + path].get.responses["200"].content["application/json"]
    .examples[key].value;
const settings: Settings = {
  source_id: "a".repeat(64),
  timezone: "UTC",
  listenbrainz_url: "https://viewer.fixture/1/",
  online_artwork: false,
};
const emptyHistory = {
  data_revision: 0, coverage: { covered_from: null, covered_to: null }, last_write_at: null,
};
const range = example("stats/overview", "threeDates").range;
const historyPage = { ...example("listens/recent", "recent"), next_cursor: null, range };
const summaryAlbum = ({ listenID, ...album }: Album) => ({ ...album, listen_id: listenID });

function catalogAlbums(rows: Listen[], query = new URLSearchParams()) {
  const limit = Number(query.get("limit") ?? 24), offset = Number(query.get("offset") ?? 0);
  const items = albums(rows);
  if (query.get("sort") === "top") items.sort((a, b) => b.plays - a.plays || binary(a.key, b.key));
  else if (!["recent", "latest"].includes(query.get("sort") ?? "")) items.sort((a, b) => b.plays - a.plays);
  const next = offset + limit;
  return { items: items.slice(offset, next).map(summaryAlbum), next_offset: next < items.length ? next : null, data_revision: 0 };
}

function catalogArtists(rows: Listen[], query = new URLSearchParams()) {
  const sort = (query.get("sort") ?? "plays") as WallPreferences["sort"];
  const metric = sort === "seconds" ? "seconds" : "plays";
  const limit = Number(query.get("limit") ?? 24), offset = Number(query.get("offset") ?? 0);
  const ranked = rankLabArtists(labArtistTotals(rows), sort);
  const filtered = query.get("positive_only") === "true" ? ranked.filter(artist => artist[metric] > 0) : ranked;
  const covers = query.get("covers") === "true" ? topAlbumsByArtist(rows) : undefined;
  const tracks = new Map(artists(rows).map(artist => [artist.name, artist.songs.length]));
  const next = offset + limit;
  return {
    items: filtered.slice(offset, next).map(artist => {
      const cover = covers?.get(artist.name);
      return { ...artist, recent: new Date(artist.recent).toISOString(), tracks: tracks.get(artist.name), cover: cover ? summaryAlbum(cover) : undefined };
    }),
    next_offset: next < filtered.length ? next : null, data_revision: 0, count: filtered.length, total_count: ranked.length,
    total: ranked.reduce((sum, artist) => sum + artist[metric], 0),
  };
}
function activityDetails(rows: Listen[], activity = example("stats/activity", "threeDates")) {
  return {
    ...activity,
    days: activity.days.map((day: { date: string }) => {
      const plays = rows.filter(row => row.played_at.slice(0, 10) === day.date);
      const names = dailyTopArtists(plays);
      const counts = new Map(segments(plays, names).map(segment => [segment.rank, segment.count]));
      const album = topAlbum(plays);
      return { ...day, artists: names, segments: [...names, "Others"].map((_, i) => counts.get(i + 1) ?? 0),
        ...(album ? { album: summaryAlbum(album) } : {}) };
    }),
  };
}

const profile: Profile = { username: "fixture-listener", has_avatar: false, avatar_version: 0, is_admin: false, bio: "" };
const defaults: Record<string, unknown> = {
  "auth/session": profile,
  "settings": settings,
  "stats/velocity": { artists: ["Glass Harbor"], series: [{ artist: "Glass Harbor", values: Array(365).fill(3) }] },
  "stats/overview": example("stats/overview", "threeDates"),
  "stats/rankings": example("stats/rankings", "collaborations"),
  "stats/activity": activityDetails(historyPage.items),
  "stats/artist-map": { nodes: artistPlayCounts(historyPage.items), edges: connections(historyPage.items), latest: historyPage.items[0].played_at },
  "stats/breakdown": { ...duration(historyPage.items), plays: historyPage.items.length, artists: artists(historyPage.items), recent: historyPage.items },
  "stats/comparison": example("stats/comparison", "zeroBaseline"),
  "history/status": example("history/status", "saved"),
  "listens": historyPage,
  "library/albums": catalogAlbums(historyPage.items),
  "library/artists": catalogArtists(historyPage.items),
  "listenbrainz/tokens": [],
  "profiles/visibility": { public: false, sections: [] },
  "artwork/lookup": { albums: {}, artists: {} },
};
const apiPath = (url: string) => new URL(url, "http://localhost").pathname.replace("/api/v1/", "");
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), {
  headers: { "content-type": "application/json" },
  status,
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  history.replaceState(null, "", "/");
  localStorage.clear();
});
it("renders contract counts and keeps history visible if a status update fails", async () => {
  let unavailable = false;
  vi.stubGlobal("fetch", vi.fn(async (input: string) => {
    const path = apiPath(input);
    if (unavailable && path === "history/status") return json({ error: { message: "History status unavailable." } }, 503);
    return json(defaults[path]);
  }));
  render(<App />);
  await screen.findByText("Magnet Kites");
  unavailable = true;
  fireEvent(document, new Event("visibilitychange"));
  await screen.findByText("History status unavailable.");
  expect(await screen.findByText("Magnet Kites")).toBeTruthy();
  expect(screen.getByText("Duration unavailable")).toBeTruthy();
  const summary = within(screen.getByRole("region", { name: "Listening summary" }));
  expect(summary.getAllByRole("link")).toHaveLength(2);
  expect(document.querySelectorAll("img")).toHaveLength(0);
  expect(summary.getByText("6 min")).toBeTruthy();
  const disclosure = summary.getByLabelText("Listening time details");
  const details = disclosure.closest("details");
  expect(details?.open).toBe(false);
  fireEvent.click(disclosure);
  expect(details?.open).toBe(true);
  expect(summary.getByText("2 listens without duration")).toBeTruthy();

  const chart = await screen.findByRole("group", { name: "Daily plays by artist" });
  const segment = within(chart).getAllByRole("link")[0];
  fireEvent.focus(segment);
  const tip = chart.closest(".daily-activity")?.querySelector(".stack-segment-tip");
  expect(tip?.querySelector("strong")?.textContent).toBeTruthy();
  expect(tip?.closest(".stack-chart-scroll")).toBeNull();
  fireEvent.blur(segment);
  expect(chart.closest(".daily-activity")?.querySelector(".stack-segment-tip")).toBeNull();
});

it("links each daily Other segment to that day’s remaining artists", async () => {
  const overviewActivity = defaults["stats/activity"] as { days: { date: string; plays: number | null; scan_status: string }[] };
  const [first, second] = overviewActivity.days;
  const plays = [first, second].flatMap(({ date }, day) =>
    (day === 0 ? ["A", "A", "B", "C", "D"] : ["D", "D", "E", "F", "G"]).map((artist, i) => ({
      ...historyPage.items[0], id: `${date}-${i}`, played_at: `${date}T12:00:00Z`, artists: [artist],
    })),
  );
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    if (path === "stats/activity") return json(activityDetails(plays, {
      ...overviewActivity, days: [first, second].map(day => ({ ...day, plays: 5, scan_status: "scanned" })),
    }));
    return json(defaults[path]);
  }));
  render(<App />);
  const chart = within(await screen.findByRole("group", { name: "Daily plays by artist" }));
  const links = chart.getAllByRole("link", { name: /Other, 1 play/ });
  const targets = links.map(link => new URLSearchParams(link.getAttribute("href")?.split("?")[1]));
  expect(targets.map(query => query.get("from"))).toEqual([first.date, second.date]);
  expect(targets.map(query => query.getAll("exclude"))).toEqual([["A", "B", "C"], ["D", "E", "F"]]);
});

it("manages multiple hidden API keys in Navidrome Preferences", async () => {
  let generation = 0;
  const keys = new Map<string, { id: string; suffix: string }>();
  const copied = vi.fn().mockResolvedValue(undefined);
  const confirm = vi.fn().mockReturnValueOnce(false).mockReturnValue(true);
  const readSecret = vi.fn((id: string) => json({ token: "synthetic-key-" + id }));
  vi.stubGlobal("confirm", confirm);
  vi.stubGlobal("navigator", Object.assign(Object.create(window.navigator), { clipboard: { writeText: copied } }));
  vi.stubGlobal("fetch", vi.fn(async (input: string, init?: RequestInit) => {
    const path = apiPath(input);
    if (path === "history/status") return json(emptyHistory);
    if (path.startsWith("listenbrainz/tokens")) {
      expect(new Headers(init?.headers).get("X-Viewer-Account")).toBe(profile.username);
      expect(init?.body).toBeUndefined();
      const id = new URL(input, "http://localhost").searchParams.get("id")!;
      if (path.endsWith("/secret")) return readSecret(id);
      if (init?.method === "POST") {
        const key = { id: String(++generation), suffix: "key" + generation };
        keys.set(key.id, key);
        return json(key, 201);
      }
      if (init?.method === "DELETE") {
        keys.delete(id);
        return new Response(null, { status: 204 });
      }
      return json([...keys.values()].reverse());
    }
    return json(defaults[path]);
  }));
  render(<App />);
  await screen.findByRole("heading", { name: "No listens yet" });
  fireEvent.click(screen.getByRole("link", { name: "Open Preferences" }));
  const panel = within(await screen.findByRole("region", { name: "Navidrome" }));
  expect(panel.getByLabelText("ListenBrainz base URL")).toHaveProperty("value", settings.listenbrainz_url);
  await panel.findByText("You haven’t generated any API keys yet.");
  fireEvent.click(panel.getByRole("button", { name: "Generate API key" }));
  expect(await panel.findByLabelText("API key ending in key1")).toHaveProperty("value", "••••••••••••key1");
  fireEvent.click(panel.getByRole("button", { name: "Generate API key" }));
  const second = await panel.findByLabelText<HTMLInputElement>("API key ending in key2");
  expect(panel.getAllByRole("listitem")).toHaveLength(2);
  expect(readSecret).not.toHaveBeenCalled();

  fireEvent.click(panel.getByRole("button", { name: "Copy API key ending in key2" }));
  expect(await panel.findByText("API key copied.")).toBeTruthy();
  expect(copied).toHaveBeenCalledWith("synthetic-key-2");
  expect(second.value).toBe("••••••••••••key2");
  fireEvent.click(panel.getByRole("button", { name: "Show API key ending in key2" }));
  await waitFor(() => expect(second.value).toBe("synthetic-key-2"));
  fireEvent.click(panel.getByRole("button", { name: "Hide API key ending in key2" }));
  expect(second.value).toBe("••••••••••••key2");
  fireEvent.click(panel.getByRole("button", { name: "Show API key ending in key2" }));
  await waitFor(() => expect(second.value).toBe("synthetic-key-2"));

  fireEvent.click(screen.getByRole("button", { name: "Appearance" }));
  await waitFor(() => expect(screen.queryByLabelText("API key ending in key2")).toBeNull());
  fireEvent.click(screen.getByRole("button", { name: "Navidrome" }));
  const reopened = within(await screen.findByRole("region", { name: "Navidrome" }));
  expect(await reopened.findByLabelText("API key ending in key2")).toHaveProperty("value", "••••••••••••key2");
  const remove = reopened.getByRole("button", { name: "Delete API key ending in key2" });
  fireEvent.click(remove);
  expect(reopened.getAllByRole("listitem")).toHaveLength(2);
  fireEvent.click(remove);
  expect(await reopened.findByText("API key deleted.")).toBeTruthy();
  expect(reopened.queryByLabelText("API key ending in key2")).toBeNull();
  expect(reopened.getByLabelText("API key ending in key1")).toBeTruthy();
  expect(Object.values(localStorage).join(" ")).not.toContain("synthetic-key");
});

it("refreshes listening history when the saved revision changes", async () => {
  let received = false;
  const fetcher = vi.fn(async (input: string) => {
    const path = apiPath(input);
    if (received && path === "history/status") return json({ ...example(path, "saved"), data_revision: 3 });
    if (received && path === "listens") return json({
      ...historyPage,
      items: [{ ...historyPage.items[0], title: "Paper Satellites (New listen)" }],
    });
    return json(defaults[path]);
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByText("Magnet Kites");
  received = true;
  fireEvent(document, new Event("visibilitychange"));
  await screen.findByText("Paper Satellites (New listen)");
});

it("shows photo attribution next to the cached artist image", async () => {
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    if (path !== "artwork/lookup") return json(defaults[path]);
    return json({ albums: {}, artists: { "Glass Harbor": {
      key: "a".repeat(64), mode: "auto", state: "ready", image_url: "/api/v1/artwork/image?key=fixture",
      credit: "Ada Example", license: "CC BY-SA 4.0",
      license_url: "https://creativecommons.org/licenses/by-sa/4.0/",
      source_url: "https://commons.wikimedia.org/wiki/File:Fixture.jpg", musicbrainz_id: "",
    } } });
  }));
  render(<App />);
  expect((await screen.findByRole("img", { name: "Photo of Glass Harbor" })).getAttribute("src")).toMatch(/^\/api\/v1\//);
  expect(screen.getByText(/Ada Example/)).toBeTruthy();
  expect(screen.getByRole("link", { name: "CC BY-SA 4.0" }).getAttribute("href")).toContain("creativecommons.org");
  expect(screen.getByRole("link", { name: "Wikimedia Commons" }).getAttribute("href")).toContain("commons.wikimedia.org");
});
it("renders a failed live API as an error, never fixture counts or albums", async () => {
  vi.stubGlobal("THEMES", []);
  vi.stubGlobal("applyThemeChoice", () => ({ id: "dark" }));
  vi.stubGlobal(
    "fetch",
    vi.fn(
      async () =>
        new Response(
          JSON.stringify({
            error: { message: "The local history store is unavailable." },
          }),
          { status: 503, headers: { "content-type": "application/json" } },
        ),
    ),
  );
  render(<App />);
  expect((await screen.findAllByRole("alert")).length).toBeGreaterThan(0);
  expect(screen.queryByRole("region", { name: "Listening summary" })).toBeNull();
  expect(document.body.textContent).not.toContain("In Rainbows");
});

it("defaults to Lifetime, keeps the week chart bounded, and switches to a recent timeframe", async () => {
  const overviewRanges: URLSearchParams[] = [];
  const chartRanges: URLSearchParams[] = [];
  const comparisons = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    const params = new URL(url, "http://localhost").searchParams;
    if (path === "history/status") return json({
      ...defaults[path] as object,
      coverage: { covered_from: "2022-01-01T00:00:00Z", covered_to: "2026-02-14T12:00:00Z" },
    });
    if (path === "stats/activity") chartRanges.push(params);
    if (path === "stats/comparison") comparisons();
    if (path === "stats/overview") {
      overviewRanges.push(params);
      const isRecent = params.get("start_date") !== "2022-01-01";
      return json({
        range,
        totals: { plays: 2, unique_artists: 1, unique_tracks: 2, known_duration_seconds: 0,
          plays_with_duration: 0, plays_without_duration: 2, estimated_duration_seconds: isRecent ? 3900 : 180, plays_with_estimated_duration: 1 },
      });
    }
    return json(defaults[path]);
  }));
  render(<App />);
  const timeframe = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Timeframe" });
  expect(timeframe.value).toBe("lifetime");
  expect(screen.queryByRole("button", { name: "Previous period" })).toBeNull();
  expect(await screen.findByText("≈ 3 min")).toBeTruthy();
  fireEvent.click(screen.getByLabelText("Listening time details"));
  expect(screen.getByText("1 estimated from track length")).toBeTruthy();
  expect(screen.getByText("1 listen without duration")).toBeTruthy();
  expect(overviewRanges[0].get("start_date")).toBe("2022-01-01");
  expect(overviewRanges[0].get("end_date")).toBe("2026-02-15");
  expect(chartRanges[0].get("start_date")).toBe("2026-02-08");
  expect(comparisons).not.toHaveBeenCalled();
  fireEvent.change(timeframe, { target: { value: "week" } });
  const arrows = screen.getByRole("button", { name: "Previous period" }).parentElement;
  expect(timeframe.previousElementSibling).toBe(arrows);
  await waitFor(() => expect(comparisons).toHaveBeenCalledOnce());
  const last = overviewRanges.at(-1)!;
  expect(Date.parse(last.get("end_date")!) - Date.parse(last.get("start_date")!)).toBe(7 * 86400000);
  const time = await screen.findByRole("button", { name: "≈ 1 h 5 min. Show listening time in minutes" });
  fireEvent.click(time);
  expect(screen.getByRole("button", { name: "≈ 65 min. Show listening time in hours" })).toBeTruthy();
  fireEvent.change(timeframe, { target: { value: "custom" } });
  expect(screen.getByLabelText("From (inclusive)")).toBeTruthy();
});

it("keeps foss.fm behind sign-in and opens Preferences after registration", async () => {
  let authenticated = false;
  const fetcher = vi.fn(async (input: string, init?: RequestInit) => {
    switch (apiPath(input)) {
      case "auth/session":
        return authenticated ? json(profile) : json({ error: { message: "Sign in to continue." } }, 401);
      case "auth/register":
        expect(JSON.parse(String(init?.body))).toEqual({
          username: profile.username, password: "Synthetic passphrase for registration",
        });
        authenticated = true;
        return json(profile, 201);
      case "settings":
        expect(new Headers(init?.headers).get("X-Viewer-Account")).toBe(profile.username);
        return json(settings);
      case "history/status":
        return json(emptyHistory);
      case "listenbrainz/tokens":
        return json([]);
      case "profiles/visibility":
        return json(defaults["profiles/visibility"]);
      case "auth/logout":
        authenticated = false;
        return new Response(null, { status: 204 });
      default:
        throw new Error("Unexpected request");
    }
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByRole("heading", { name: "Sign in to foss.fm" });
  expect(fetcher.mock.calls.map(([input]) => apiPath(input))).toEqual(["auth/session"]);
  location.hash = "#register";
  await screen.findByRole("heading", { name: "Create your account" });
  fireEvent.change(screen.getByLabelText(/Username/), { target: { value: profile.username } });
  fireEvent.change(screen.getByLabelText("Password", { exact: true }), { target: { value: "Synthetic passphrase for registration" } });
  fireEvent.click(screen.getByRole("button", { name: "Create account" }));
  await screen.findByRole("heading", { name: "No listens yet" });
  fireEvent.click(screen.getByRole("link", { name: "Open Preferences" }));
  fireEvent.click(await screen.findByRole("button", { name: "Account" }));
  fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
  await screen.findByRole("heading", { name: "Sign in to foss.fm" });
  expect(screen.queryByRole("heading", { name: "Preferences" })).toBeNull();
});

it("shows a not-found page at an unknown URL without loading account data", () => {
  history.replaceState(null, "", "/missing-page");
  const fetcher = vi.fn();
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  expect(screen.getByRole("heading", { name: "Page not found" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "Back to foss.fm" }).getAttribute("href")).toBe("/");
  expect(fetcher).not.toHaveBeenCalled();
});

it("applies seasonal decorations only for a selected theme and restores the choice after reload", async () => {
  history.replaceState(null, "", "/#settings");
  vi.stubGlobal("fetch", vi.fn(async (url: string) => json(defaults[apiPath(url)])));
  const app = render(<App />);
  const theme = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Theme" });
  expect(theme.value).toBe("default");
  expect(document.querySelector(".seasonal-corners, .seasonal-avatar")).toBeNull();

  fireEvent.change(theme, { target: { value: "christmas" } });
  expect(document.querySelectorAll(".seasonal-corners[data-season='christmas'] .seasonal-bulb")).toHaveLength(12);
  fireEvent.click(screen.getByRole("button", { name: "Dark" }));
  expect(theme.value).toBe("christmas");
  expect(document.documentElement.style.getPropertyValue("--bg")).toBe("#111e1b");

  app.unmount();
  history.replaceState(null, "", "/#overview");
  render(<App />);
  const avatar = await screen.findByRole("link", { name: "Open your profile" });
  expect(avatar.closest(".seasonal-avatar")?.getAttribute("data-season")).toBe("christmas");

  fireEvent.click(avatar);
  await screen.findByRole("heading", { name: "View profile" });
  expect(document.querySelector(".account-details .seasonal-avatar[data-season='christmas'] .seasonal-avatar-hat")).toBeTruthy();
  fireEvent.click(screen.getByRole("link", { name: "Preferences" }));
  fireEvent.change(await screen.findByRole("combobox", { name: "Theme" }), { target: { value: "halloween" } });
  expect(document.querySelectorAll(".seasonal-corners[data-season='halloween'] .seasonal-lantern")).toHaveLength(2);
  expect(document.querySelector(".seasonal-bulb")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Reset appearance" }));
  expect(document.querySelector(".seasonal-corners, .seasonal-avatar")).toBeNull();
});

it("restores a saved navigation color and can switch back to the theme color", async () => {
  history.replaceState(null, "", "/#settings?section=navigation");
  localStorage.setItem(`viewer:${profile.username}:appearance`, JSON.stringify({ nav: "#285354", layout: "top" }));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => json(defaults[apiPath(url)])));
  render(<App />);
  const navigation = await screen.findByRole("navigation", { name: "Main navigation" });
  const shell = navigation.closest<HTMLElement>(".app-shell")!;
  expect(shell.dataset.layout).toBe("top");
  expect(shell.style.getPropertyValue("--nav-bg")).toBe("#285354");

  fireEvent.click(screen.getByRole("button", { name: "Use theme color" }));
  expect(shell.style.getPropertyValue("--nav-bg")).toBe("");
  expect((screen.getByRole("textbox", { name: "Navigation color hex color" }) as HTMLInputElement).value).not.toBe("#285354");
});

it("switches interface styles independently of the theme and remembers the choice", async () => {
  history.replaceState(null, "", "/#settings");
  localStorage.setItem(`viewer:${profile.username}:appearance`, JSON.stringify({ mode: "light" }));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => json(defaults[apiPath(url)])));
  const app = render(<App />);
  const root = document.documentElement;
  const style = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Interface style" });
  expect(style.value).toBe("material");
  expect(root.style.getPropertyValue("--bg")).toBe("#f8f7ff");

  fireEvent.change(style, { target: { value: "classic" } });
  expect(root.dataset.interfaceStyle).toBe("classic");
  expect(root.style.getPropertyValue("--bg")).toBe("#ffffff");
  fireEvent.change(screen.getByRole("combobox", { name: "Theme" }), { target: { value: "christmas" } });

  app.unmount();
  render(<App />);
  const restored = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Interface style" });
  expect(restored.value).toBe("classic");
  fireEvent.change(restored, { target: { value: "material" } });
  expect(root.dataset.interfaceStyle).toBe("material");
  expect((screen.getByRole("combobox", { name: "Theme" }) as HTMLSelectElement).value).toBe("christmas");
  expect(root.style.getPropertyValue("--bg")).toBe("#f3f8f6");
});

it("finds artwork shape choices by name and saves each shape independently", async () => {
  history.replaceState(null, "", "/#settings");
  localStorage.setItem(`viewer:${profile.username}:appearance`, JSON.stringify({
    interfaceShape: "skew", artistShape: "skew", albumShape: "skew",
  }));
  vi.stubGlobal("fetch", vi.fn(async (url: string) => json(defaults[apiPath(url)])));
  const app = render(<App />);
  const buttons = await screen.findByRole("group", { name: "Buttons and menus" });
  expect(within(buttons).queryByRole("button", { name: "Soft slant" })).toBeNull();
  expect(document.documentElement.dataset).toMatchObject({
    interfaceShape: "default", albumArtwork: "rounded", artistArtwork: "rounded",
  });
  fireEvent.click(within(buttons).getByRole("button", { name: "Arch" }));
  fireEvent.change(screen.getByRole("searchbox", { name: "Search settings" }), { target: { value: "rounded triangle" } });
  expect(screen.getByRole("button", { name: "Artist and profile photo shape Artwork" })).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Album cover shape Artwork" }));
  const albums = await screen.findByRole("group", { name: "Album covers" });
  const artists = screen.getByRole("group", { name: "Artist and profile photos" });
  expect(within(albums).queryByRole("button", { name: "Soft slant" })).toBeNull();
  expect(within(artists).queryByRole("button", { name: "Soft slant" })).toBeNull();
  fireEvent.click(within(albums).getByRole("button", { name: "Padded X" }));
  fireEvent.click(within(artists).getByRole("button", { name: "Flower" }));
  expect(within(albums).queryByRole("button", { name: "Diamond" })).toBeNull();

  app.unmount();
  render(<App />);
  const restored = await screen.findByRole("group", { name: "Album covers" });
  expect(within(restored).getByRole("button", { name: "Padded X" }).getAttribute("aria-pressed")).toBe("true");
  expect(document.documentElement.dataset).toMatchObject({
    interfaceShape: "arch", albumArtwork: "cross", artistArtwork: "flower",
  });
});

it("keeps a fixed-mode theme selected and explains which mode it uses", async () => {
  history.replaceState(null, "", "/#settings");
  vi.stubGlobal("fetch", vi.fn(async (url: string) => json(defaults[apiPath(url)])));
  render(<App />);
  const theme = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Theme" });
  fireEvent.change(theme, { target: { value: "graphite" } });
  const light = screen.getByRole<HTMLButtonElement>("button", { name: "Light" });
  expect(light.disabled).toBe(true);
  expect(screen.getByText(/Graphite uses dark mode/)).toBeTruthy();
  fireEvent.click(light);
  expect(theme.value).toBe("graphite");

  fireEvent.change(theme, { target: { value: "nord" } });
  expect(light.disabled).toBe(false);
  fireEvent.click(light);
  expect(theme.value).toBe("nord");
  expect(document.documentElement.dataset.themeMode).toBe("light");
});

it("remembers Studio and renders listening data without loading artwork", async () => {
  history.replaceState(null, "", "/#settings");
  localStorage.setItem(`viewer:${profile.username}:appearance`, JSON.stringify({ mode: "light" }));
  const fetcher = vi.fn(async (url: string) => {
    const path = apiPath(url);
    return json(path === "auth/session" ? { ...profile, has_avatar: true } : defaults[path]);
  });
  vi.stubGlobal("fetch", fetcher);
  const app = render(<App />);
  const style = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Interface style" });
  const root = document.documentElement;

  fireEvent.change(style, { target: { value: "studio" } });
  expect(root.hasAttribute("data-studio")).toBe(true);
  expect(root.style.getPropertyValue("--bg")).toBe("#f2f5f7");
  fireEvent.change(screen.getByRole("combobox", { name: "Theme" }), { target: { value: "christmas" } });
  expect(root.style.getPropertyValue("--bg")).toBe("#f3f8f6");

  app.unmount();
  fetcher.mockClear();
  history.replaceState(null, "", "/#overview");
  render(<App />);
  const table = within(await screen.findByRole("table", { name: "Albums" }));
  expect(root.hasAttribute("data-studio")).toBe(true);
  expect(table.getByRole("columnheader", { name: "Plays" })).toBeTruthy();
  expect(table.getByRole("link", { name: "Night Index" }).getAttribute("href")).toMatch(/^#album\?/);
  expect(table.getByRole("link", { name: "Glass Harbor" })).toBeTruthy();
  expect(table.getByRole("cell", { name: "1" })).toBeTruthy();
  expect(document.querySelector("img, .sleeve-fallback, .listener-picture, .seasonal-corners")).toBeNull();
  expect(fetcher.mock.calls.map(([url]) => apiPath(url))).not.toContain("artwork/lookup");
  expect(fetcher.mock.calls.map(([url]) => apiPath(url))).not.toContain("auth/avatar");

  fireEvent.click(screen.getByRole("link", { name: "Labs" }));
  const labs = await screen.findByRole("region", { name: "Listening experiments" });
  expect(within(labs).getAllByRole("link")).toHaveLength(7);
  expect(document.querySelector(".experiment-preview, .lab-feature-art")).toBeNull();

  fireEvent.click(screen.getByRole("link", { name: "Preferences" }));
  expect((await screen.findByRole<HTMLSelectElement>("combobox", { name: "Interface style" })).value).toBe("studio");
  fireEvent.click(screen.getByRole("button", { name: "Artwork" }));
  await screen.findByText(/Studio hides artwork/);
  expect(screen.queryByRole("group", { name: "Album covers" })).toBeNull();
  fireEvent.click(screen.getByRole("link", { name: "Change interface style" }));
  await screen.findByRole("combobox", { name: "Interface style" });
  fireEvent.click(screen.getByRole("button", { name: "Reset appearance" }));
  expect(root.hasAttribute("data-studio")).toBe(false);
});

it("shows the listener's profile header and puts all seven tools inside Labs", async () => {
  const fetcher = vi.fn(async (url: string) => json(defaults[apiPath(url)]));
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByRole("heading", { name: profile.username });
  expect(screen.getByRole("link", { name: "Open your profile" }).getAttribute("href")).toBe("#profile");
  const navigation = screen.getByRole("navigation", { name: "Main navigation" });
  expect(within(navigation).queryByRole("link", { name: "Artist map" })).toBeNull();
  fireEvent.click(within(navigation).getByRole("link", { name: "Labs" }));
  await screen.findByRole("heading", { name: "Labs" });
  expect(within(navigation).getByRole("link", { name: "Labs" }).getAttribute("aria-current")).toBe("page");
  await screen.findByRole("heading", { name: "Album quilt" });
  for (const name of ["Album quilt", "Activity history", "Artist velocity", "Listening grid", "Artist bubbles", "Artist wall", "Artist map"]) {
    expect(screen.getByRole("heading", { name })).toBeTruthy();
  }
  const gallery = within(screen.getByRole("region", { name: "More listening experiments" }));
  const map = gallery.getByRole("link", { name: /Artist map/ });
  await waitFor(() => expect(map.querySelectorAll(".experiment-map line")).toHaveLength(1));
  const activity = gallery.getByRole("link", { name: /Activity history/ });
  await waitFor(() => expect(activity.querySelectorAll(".activity-preview [data-level='4']").length).toBeGreaterThan(0));
  const calendar = gallery.getByRole("link", { name: /Listening grid/ });
  expect(calendar.querySelector(".experiment-month [data-played]")?.textContent).toBeTruthy();
  expect(fetcher.mock.calls.some(([url]) => apiPath(url) === "listens/collection")).toBe(false);
  const wall = gallery.getByRole("link", { name: /Artist wall/ });
  expect(within(wall).getByText("North Circuit")).toBeTruthy();
  fireEvent.click(screen.getByRole("link", { name: "Open quilt editor" }));
  await screen.findByRole("heading", { name: "Quilt settings" });
  expect(screen.getByRole("button", { name: "Download PNG" })).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Choose an experiment"), { target: { value: "velocity" } });
  await screen.findByRole("heading", { name: "Artist velocity" });
  expect(await screen.findByRole("slider", { name: "Inspect day" })).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Choose an experiment"), { target: { value: "bubbles" } });
  await screen.findByRole("heading", { name: "Artist shares" });
  fireEvent.click(screen.getByRole("button", { name: "Listening time" }));
  fireEvent.change(screen.getByLabelText("Choose an experiment"), { target: { value: "wall" } });
  await screen.findByRole("region", { name: "Artists ranked by plays" });
  fireEvent.click(screen.getByRole("button", { name: "List" }));
  expect(document.querySelector(".wall-list-mode")).toBeTruthy();
});

it.each(["#artists", "#labs/wall"])("uses each artist's most-played album cover in the selected timeframe at %s", async (hash) => {
  history.replaceState(null, "", "/" + hash);
  const now = Date.now();
  const day = (offset: number) => new Date(now + offset * 86400000).toISOString();
  const seed = historyPage.items[0];
  const entries = [
    { ...seed, id: "recent", played_at: day(-1), album: "Night Index", artists: ["Glass Harbor"] },
    { ...seed, id: "collaboration-1", played_at: day(-80), album: "Folded Maps", artists: ["Glass Harbor", "North Circuit"] },
    { ...seed, id: "collaboration-2", played_at: day(-81), album: "Folded Maps", artists: ["Glass Harbor", "North Circuit"] },
    { ...seed, id: "no-album", played_at: day(-1), album: null, artists: ["Amber Current"] },
  ].map(row => ({ ...row, release_mbid: null, album_artists: undefined }));
  const artistLookups: string[][] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = apiPath(url);
    if (path === "history/status") return json({ ...example(path, "saved"), coverage: { covered_from: day(-90), covered_to: day(1) } });
    if (path === "library/artists") {
      const query = new URL(url, "http://localhost").searchParams;
      const start = query.get("start_date") ?? "";
      const end = query.get("end_date") ?? "9999-12-31";
      return json(catalogArtists(entries.filter(row => start <= row.played_at.slice(0, 10) && row.played_at.slice(0, 10) < end), query));
    }
    if (path === "artwork/lookup") {
      const { album_listen_ids: ids, artists }: { album_listen_ids: string[]; artists: string[] } = JSON.parse(String(init?.body));
      artistLookups.push(artists);
      return json({ artists: {}, albums: Object.fromEntries(ids.map(id => [id, {
        key: id, state: "ready", mode: "local", image_url: `/api/v1/artwork/image?key=${id}`,
      }])) });
    }
    return json(defaults[path]);
  }));
  render(<App />);

  const card = (name: RegExp) => within(screen.getByRole("link", { name }));
  await waitFor(() => expect(card(/Glass Harbor/).getByRole("img", { name: "Cover of Folded Maps" })).toBeTruthy());
  expect(card(/North Circuit/).getByRole("img", { name: "Cover of Folded Maps" })).toBeTruthy();
  expect(card(/Amber Current/).getByRole("img", { name: "Artwork unavailable for Amber Current" })).toBeTruthy();
  expect(artistLookups.length).toBeGreaterThan(0);
  expect(artistLookups.flat()).toEqual(hash === "#artists" ? expect.arrayContaining(["Glass Harbor", "Amber Current"]) : []);

  fireEvent.change(screen.getByLabelText("Timeframe"), { target: { value: "week" } });
  await waitFor(() => expect(card(/Glass Harbor/).getByRole("img", { name: "Cover of Night Index" })).toBeTruthy());
});

it("pages through catalog albums without fetching the plays behind them", async () => {
  history.replaceState(null, "", "/#albums");
  const rows = Array.from({ length: 28 }, (_, index) => {
    const row: Listen = { ...historyPage.items[0], id: `album-${index}`, album: `Catalog album ${index}`, release_mbid: undefined };
    return { ...row, album_artists: row.artists };
  });
  const requests: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    requests.push(path);
    if (path === "library/albums") return json(catalogAlbums(rows, new URL(url, "http://localhost").searchParams));
    return json(defaults[path]);
  }));
  render(<App />);
  const button = await screen.findByRole("button", { name: "Load more" });
  expect(screen.queryByRole("link", { name: "Catalog album 27 album" })).toBeNull();
  fireEvent.click(button);
  expect(await screen.findByRole("link", { name: "Catalog album 27 album" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
  location.hash = "settings";
  await screen.findByRole("heading", { name: "Preferences" });
  location.hash = "albums";
  expect(await screen.findAllByRole("link", { name: "Catalog album 27 album" })).toHaveLength(1);
  expect(requests.filter(path => path === "library/albums")).toHaveLength(2);
  expect(requests.filter(path => path.startsWith("listens"))).toEqual([]);
});

it("sorts the Wall by the requested metric and remembers artwork and layout choices", async () => {
  history.replaceState(null, "", "/#labs/wall");
  const seed = historyPage.items[0];
  const day = (offset: number) => new Date(Date.now() + offset * 86400000).toISOString();
  const plays = [
    { id: "latest", artists: ["Amber Current"], album: "Fresh Window", played_at: day(-1), duration_seconds: 35 },
    { id: "long", artists: ["North Circuit"], album: "Night Index", played_at: day(-2), duration_seconds: 600 },
    { id: "short-1", artists: ["Glass Harbor"], album: "Folded Maps", played_at: day(-3), duration_seconds: 45 },
    { id: "short-2", artists: ["Glass Harbor"], album: "Folded Maps", played_at: day(-4), duration_seconds: 30 },
  ].map(row => ({ ...seed, ...row, release_mbid: null, album_artists: row.artists }));
  const image = (id: string) => ({ key: id, state: "ready", mode: "local", image_url: `/api/v1/artwork/image?key=${id}` });
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = apiPath(url);
    if (path === "history/status") return json({ ...example(path, "saved"), coverage: { covered_from: day(-5), covered_to: day(1) } });
    if (path === "library/artists") return json(catalogArtists(plays, new URL(url, "http://localhost").searchParams));
    if (path === "artwork/lookup") {
      const request = JSON.parse(String(init?.body)) as { album_listen_ids: string[]; artists: string[] };
      return json({ artists: request.artists.includes("Glass Harbor") ? { "Glass Harbor": image("photo") } : {},
        albums: Object.fromEntries(request.album_listen_ids.map(id => [id, image(id)])) });
    }
    return json(defaults[path]);
  }));
  const app = render(<App />);
  const ranked = (name: string) => within(screen.getByRole("region", { name })).getAllByRole("link");
  await screen.findByRole("region", { name: "Artists ranked by plays" });
  expect(ranked("Artists ranked by plays")[0].textContent).toContain("Glass Harbor");
  fireEvent.change(screen.getByLabelText("Sort by"), { target: { value: "seconds" } });
  await screen.findByRole("region", { name: "Artists ranked by listening time" });
  expect(ranked("Artists ranked by listening time")[0].textContent).toContain("North Circuit");
  fireEvent.change(screen.getByLabelText("Sort by"), { target: { value: "recent" } });
  await screen.findByRole("region", { name: "Artists ranked by recency" });
  expect(ranked("Artists ranked by recency")[0].textContent).toContain("Amber Current");

  fireEvent.click(screen.getByText("Artwork and layout"));
  fireEvent.change(screen.getByLabelText("Gallery density"), { target: { value: "compact" } });
  fireEvent.change(screen.getByLabelText("Image fit"), { target: { value: "whole" } });
  fireEvent.change(screen.getByLabelText("Artwork source"), { target: { value: "fallback" } });
  fireEvent.change(screen.getByLabelText("Show"), { target: { value: "5" } });
  const photo = await screen.findByRole("img", { name: "Photo of Glass Harbor" });
  fireEvent.error(photo);
  expect(await screen.findByRole("img", { name: "Cover of Folded Maps" })).toBeTruthy();
  expect(await screen.findByRole("img", { name: "Cover of Night Index" })).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "List" }));
  app.unmount();
  render(<App />);
  const restored = await screen.findByRole("region", { name: "Artists ranked by recency" });
  expect(restored.classList.contains("wall-list-mode")).toBe(true);
  expect(restored.getAttribute("data-density")).toBe("compact");
  expect(restored.getAttribute("data-fit")).toBe("whole");
  expect((screen.getByLabelText("Show") as HTMLSelectElement).value).toBe("5");
  expect(await screen.findByRole("img", { name: "Photo of Glass Harbor" })).toBeTruthy();
});

it("uses a most-played album across the selected period for the banner and recovers from broken covers", async () => {
  const today = new Date().toISOString().slice(0, 10);
  const tomorrow = new Date(Date.now() + 86400000).toISOString();
  const importedFrom = new Date(Date.now() - 366 * 86400000).toISOString();
  const oldPlay = new Date(Date.now() - 180 * 86400000).toISOString();
  const seed = historyPage.items[0];
  const recent = Array.from({ length: 6 }, (_, index) => ({ ...seed, id: `recent-${index}`, album: `Recent album ${index}`,
    release_mbid: null, played_at: `${today}T00:00:00Z` }));
  const favourite = Array.from({ length: 8 }, (_, index) => ({ ...seed, id: `favourite-${index}`, album: "Long-time favourite",
    release_mbid: null, played_at: oldPlay }));
  const queries: URLSearchParams[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = apiPath(url);
    if (path === "history/status") return json({ ...example(path, "saved"), coverage: { covered_from: importedFrom, covered_to: tomorrow } });
    if (path === "stats/rankings") {
      const query = new URL(url, "http://localhost").searchParams;
      const ranked = [...(query.get("start_date")! <= oldPlay.slice(0, 10) ? [{ listen_id: "favourite-0", title: "Long-time favourite",
        artists: seed.album_artists ?? seed.artists, plays: 8 }] : []),
        ...recent.map(row => ({ listen_id: row.id, title: row.album, artists: row.album_artists ?? row.artists, plays: 1 }))];
      return json({ ...example(path, "collaborations"), albums: ranked.slice(0, 5) });
    }
    if (path === "listens" || path === "library/albums") {
      const query = new URL(url, "http://localhost").searchParams;
      if (path === "library/albums") queries.push(query);
      const rows = [...recent, ...favourite].filter(row => (!query.get("start_date") || row.played_at.slice(0, 10) >= query.get("start_date")!) &&
        (!query.get("end_date") || row.played_at.slice(0, 10) < query.get("end_date")!));
      if (path === "library/albums") return json(catalogAlbums(rows, query));
      return json({ ...historyPage, items: rows.slice(0, Number(query.get("limit") || 1000)), next_cursor: null });
    }
    if (path === "artwork/lookup") {
      const ids: string[] = JSON.parse(String(init?.body)).album_listen_ids;
      return json({ artists: {}, albums: Object.fromEntries(ids.map(id => [id, {
        key: id, state: "ready", mode: "auto", image_url: `/api/v1/artwork/image?key=${id}`,
      }])) });
    }
    return json(defaults[path]);
  }));
  render(<App />);
  await waitFor(() => expect(document.querySelector(".listener-banner img")?.getAttribute("src")).toBe("/api/v1/artwork/image?key=favourite-0"));
  expect(queries.every(query => Date.parse(query.get("end_date")!) - Date.parse(query.get("start_date")!) <= 31 * 86400000)).toBe(true);
  expect(screen.getByRole("link", { name: "Banner album: Long-time favourite" }).getAttribute("href")).toContain("#album?");

  fireEvent.error(document.querySelector(".listener-banner img")!);
  expect(document.querySelector(".listener-banner img")?.getAttribute("src")).toBe("/api/v1/artwork/image?key=recent-0");
  fireEvent.change(screen.getByLabelText("Timeframe"), { target: { value: "week" } });
  await waitFor(() => expect(document.querySelector(".listener-banner img")?.getAttribute("src")).toBe("/api/v1/artwork/image?key=recent-0"));
  expect(screen.queryByRole("link", { name: "Banner album: Long-time favourite" })).toBeNull();
  for (let index = 0; index < 5; index++) fireEvent.error(document.querySelector(".listener-banner img")!);
  expect(document.querySelector(".listener-banner img")).toBeNull();
  expect(document.querySelector(".listener-header")?.getAttribute("data-has-artwork")).toBe("false");
  expect(screen.getByRole("heading", { name: profile.username })).toBeTruthy();
});

it.each(["#atlas", "#labs/atlas"])("keeps Artist map bookmarks working inside Labs at %s", async (hash) => {
  history.replaceState(null, "", "/" + hash);
  vi.stubGlobal("fetch", vi.fn(async (url: string) => json(defaults[apiPath(url)])));
  render(<App />);
  await screen.findByRole("heading", { name: "Artist map" });
  await screen.findByRole("region", { name: "Artist genre map" });
  expect(screen.getByRole("link", { name: "Labs" }).getAttribute("aria-current")).toBe("page");
  expect((screen.getByLabelText("Choose an experiment") as HTMLSelectElement).value).toBe("atlas");
  expect(screen.getByRole("link", { name: "All Labs" }).getAttribute("href")).toBe("#labs");
});

it("only looks up map genres on request and keeps the resulting genre bridges in the account's browser cache", async () => {
  history.replaceState(null, "", "/#labs/atlas");
  const lookedUp: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = apiPath(url);
    if (path === "library/artist-genres") {
      const { artist, source_id } = JSON.parse(String(init?.body));
      expect(source_id).toBe(settings.source_id);
      lookedUp.push(artist);
      return json({ genres: artist === "Glass Harbor" ? ["indie rock", "dream pop"] : ["shoegaze", "dream pop"] });
    }
    return json(defaults[path]);
  }));
  const app = render(<App />);
  const map = await screen.findByRole("region", { name: "Artist genre map" });
  expect(within(map).getByText("Unclassified")).toBeTruthy();
  expect(lookedUp).toEqual([]);
  fireEvent.click(screen.getByRole("button", { name: "Look up genres" }));
  await within(map).findByText("shoegaze");
  expect(lookedUp.sort()).toEqual(["Glass Harbor", "North Circuit"]);
  expect(map.querySelectorAll(".genre-bridge")).toHaveLength(1);
  fireEvent.click(within(map).getByRole("button", { name: /Glass Harbor.*indie rock/ }));
  expect(screen.getByText("Connected genres: shoegaze")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Genre links" }));
  expect(map.querySelectorAll(".genre-bridge")).toHaveLength(0);
  expect(map.querySelectorAll(".genre-credit").length).toBeGreaterThan(0);
  fireEvent.click(screen.getByRole("button", { name: "Collaboration links" }));
  expect(map.querySelectorAll(".genre-credit")).toHaveLength(0);
  fireEvent.change(screen.getByLabelText("Artists on map"), { target: { value: "8" } });
  app.unmount();
  render(<App />);
  expect(await screen.findByRole("button", { name: /North Circuit.*shoegaze/ })).toBeTruthy();
  expect((screen.getByLabelText("Artists on map") as HTMLSelectElement).value).toBe("8");
  expect(screen.getByRole("button", { name: "Genre links" }).getAttribute("aria-pressed")).toBe("false");
  expect(lookedUp).toHaveLength(2);
});

it("ranks all artists by time before choosing which bubbles to display", async () => {
  history.replaceState(null, "", "/#labs/bubbles");
  const seed = historyPage.items[0];
  const rows = Array.from({ length: 26 }, (_, index) => ({ ...seed, id: `short-${index}`,
    artists: [`Fixture artist ${Math.floor(index / 2)}`], duration_seconds: 10 }));
  rows.push({ ...seed, id: "long", artists: ["Studio Guest"], duration_seconds: 600 });
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    return json(path === "library/artists" ? catalogArtists(rows, new URL(url, "http://localhost").searchParams) : defaults[path]);
  }));
  const app = render(<App />);
  const chart = await screen.findByRole("region", { name: "Artist bubble chart" });
  expect(within(chart).queryByRole("button", { name: /Studio Guest/ })).toBeNull();
  expect(within(chart).getAllByRole("button")).toHaveLength(12);
  fireEvent.click(screen.getByRole("button", { name: "Listening time" }));
  expect(await screen.findByRole("button", { name: "Studio Guest, 69.8%" })).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Timeframe"), { target: { value: "week" } });
  app.unmount();
  const restored = render(<App />);
  expect(await screen.findByRole("button", { name: "Studio Guest, 69.8%" })).toBeTruthy();
  expect((screen.getByLabelText("Timeframe") as HTMLSelectElement).value).toBe("week");
  fireEvent.click(screen.getByRole("link", { name: "Overview" }));
  await screen.findByRole("heading", { name: profile.username });
  expect((screen.getByLabelText("Timeframe") as HTMLSelectElement).value).toBe("lifetime");
  fireEvent.click(screen.getByRole("link", { name: "Preferences" }));
  fireEvent.click(await screen.findByRole("button", { name: "Labs" }));
  const remember = await screen.findByRole("checkbox", { name: "Remember Labs choices" });
  expect((remember as HTMLInputElement).checked).toBe(true);
  fireEvent.click(remember);
  restored.unmount();
  history.replaceState(null, "", "/#labs/bubbles");
  render(<App />);
  await screen.findByRole("region", { name: "Artist bubble chart" });
  expect(screen.getByRole("button", { name: "Plays" }).getAttribute("aria-pressed")).toBe("true");
  expect((screen.getByLabelText("Timeframe") as HTMLSelectElement).value).toBe("lifetime");
});

it("bounds activity history to 366 days and opens day details without leaving Labs", async () => {
  history.replaceState(null, "", "/#labs/activity");
  const requested: URLSearchParams[] = [];
  const detailsRequests: URLSearchParams[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const params = new URL(url, "http://localhost").searchParams;
    if (apiPath(url) === "stats/activity") requested.push(params);
    if (apiPath(url) === "stats/breakdown") detailsRequests.push(params);
    return json(defaults[apiPath(url)]);
  }));
  render(<App />);
  const calendar = await screen.findByRole("group", { name: "Daily plays" });
  const range = requested.at(-1)!;
  expect(Date.parse(range.get("end_date")!) - Date.parse(range.get("start_date")!)).toBeLessThanOrEqual(366 * 86400000);
  expect(range.get("timezone")).toBe("UTC");
  fireEvent.change(screen.getByLabelText("Activity range"), { target: { value: "3" } });
  await waitFor(() => expect(requested.length).toBe(2));
  const buttons = within(await screen.findByRole("group", { name: "Daily plays" })).getAllByRole("button");
  fireEvent.keyDown(buttons.at(-1)!, { key: "Home" });
  expect(document.activeElement).toBe(buttons[0]);
  fireEvent.change(screen.getByLabelText("Choose a day"), { target: { value: "2026-02-12" } });
  fireEvent.pointerEnter(buttons.at(-1)!);
  expect((screen.getByLabelText("Choose a day") as HTMLInputElement).value).toBe("2026-02-12");
  // Native date entry can update the control before React receives a change event.
  (screen.getByLabelText("Choose a day") as HTMLInputElement).value = "2026-02-11";
  expect(detailsRequests).toHaveLength(0);
  fireEvent.click(screen.getByRole("button", { name: "View day" }));
  const details = await screen.findByRole("dialog");
  expect(within(details).getByRole("heading").textContent).toContain("11 Feb");
  expect(await screen.findByRole("heading", { name: "The day’s top three" })).toBeTruthy();
  expect(detailsRequests.map(query => [query.get("mode"), query.get("start_date"), query.get("end_date")]))
    .toEqual([["day", "2026-02-11", "2026-02-12"]]);
  expect(location.hash).toBe("#labs/activity");
});

it("shows the current streak on Overview and links to the flame gallery in Activity history", async () => {
  const days = Array.from({ length: 23 }, (_, index) => ({
    date: `2026-02-${String(index + 1).padStart(2, "0")}`,
    plays: index === 15 || index === 22 ? 0 : 2,
    scan_status: index === 22 ? "partial" : "scanned",
  }));
  const streakRanges: URLSearchParams[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    if (path !== "stats/activity") return json(defaults[path]);
    const range = new URL(url, "http://localhost").searchParams;
    const span = (Date.parse(range.get("end_date")!) - Date.parse(range.get("start_date")!)) / 86400000;
    if (span > 31) {
      streakRanges.push(range);
      return json({ ...example(path, "threeDates"), days });
    }
    return json(defaults[path]);
  }));
  render(<App />);
  const badge = await screen.findByRole("link", { name: /Current streak: 6 days/ });
  expect(badge.textContent).toContain("6-day streak");
  expect(streakRanges).toHaveLength(1);
  fireEvent.change(screen.getByLabelText("Timeframe"), { target: { value: "week" } });
  expect(badge.isConnected).toBe(true);
  expect(streakRanges).toHaveLength(1);
  fireEvent.click(badge);
  const streak = await screen.findByRole("group", { name: "Current streak" });
  expect(streakRanges).toHaveLength(1);
  const count = within(streak).getByText("6 days");
  expect(count.textContent).toContain("Candlelight");
  expect(count.textContent).toContain("Longest: 15 days");

  fireEvent.click(screen.getByRole("button", { name: "Pause flame animation" }));
  expect(streak.querySelector("[data-paused='true']")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Resume flame animation" })).toBeTruthy();

  const toggle = screen.getByText("Browse streak flames");
  fireEvent.click(toggle);
  const gallery = toggle.closest("details")!;
  expect(gallery.open).toBe(true);
  expect(within(gallery).getAllByRole("listitem")).toHaveLength(21);
  expect(gallery.querySelector('[aria-current="true"]')?.textContent).toContain("Candlelight");
  expect(within(gallery).getByText("Supernova").textContent).toContain("365 days");
});

it("loads a whole selected month for the listening grid and rejects unknown lab routes", async () => {
  history.replaceState(null, "", "/#labs/pixels");
  const requested: URLSearchParams[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    if (apiPath(url) === "stats/activity") requested.push(new URL(url, "http://localhost").searchParams);
    return json(defaults[apiPath(url)]);
  }));
  render(<App />);
  await screen.findByLabelText("Listening grid month");
  fireEvent.change(screen.getByLabelText("Listening grid month"), { target: { value: "2024-02" } });
  await waitFor(() => expect(requested.at(-1)?.get("start_date")).toBe("2024-02-01"));
  expect(requested.at(-1)?.get("end_date")).toBe("2024-03-01");
  location.hash = "labs/missing-tool";
  await screen.findByRole("heading", { name: "Page not found" });
});

it.each(["/", "/admin"])("opens Viewer after an administrator signs in from %s", async (path) => {
  history.replaceState(null, "", path);
  const admin = { ...profile, username: "operator", is_admin: true };
  const fetcher = vi.fn(async (url: string) => {
    const endpoint = apiPath(url);
    if (endpoint === "auth/session") return json({ error: { message: "Sign in required" } }, 401);
    if (endpoint === "auth/login") return json(admin);
    if (endpoint === "history/status") return json(emptyHistory);
    return json(defaults[endpoint]);
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  const button = await screen.findByRole("button", { name: "Sign in" });
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: admin.username } });
  fireEvent.change(screen.getByLabelText("Password", { exact: true }), { target: { value: "fixture-password" } });
  fireEvent.click(button);
  await screen.findByRole("heading", { name: "No listens yet" });
  expect(location.pathname).toBe("/");
  expect(fetcher.mock.calls.some(([url]) => apiPath(url).startsWith("admin/"))).toBe(false);
});

it("queues missing artwork only after online artwork is saved as enabled", async () => {
  history.replaceState(null, "", "/admin#server");
  let server = { registration_open: true, online_artwork: false, background_paused: false, ldap_access_checks: true };
  let queued = 0;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    switch (apiPath(url)) {
      case "auth/session": return json({ ...profile, is_admin: true });
      case "admin/settings":
        if (init?.method === "PUT") Object.assign(server, JSON.parse(String(init.body)));
        return json(server);
      case "admin/artwork":
        if (init?.method === "POST") queued++;
        return json({ scan_id: queued, paused: false, libraries_to_scan: queued ? 2 : 0, due_libraries: 0,
          failed_libraries: 0, issue: "", provider_issue: "", total: 0, ready: 0, missing: 0, pending: 0, retrying: 0, skipped: 0 });
      default: return json({});
    }
  }));
  render(<App />);
  const fetchArtwork = await screen.findByRole("button", { name: "Fetch all artwork" }) as HTMLButtonElement;
  expect(fetchArtwork.disabled).toBe(true);
  fireEvent.click(screen.getByRole("checkbox", { name: /Online artwork/ }));
  expect(fetchArtwork.disabled).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Save settings" }));
  await waitFor(() => expect(fetchArtwork.disabled).toBe(false));
  fireEvent.click(fetchArtwork);
  await screen.findByText("2 libraries waiting or being scanned.");
  const progress = screen.getByRole("progressbar", { name: "Finding artwork to fetch" });
  expect(progress.hasAttribute("value")).toBe(false);
  expect(fetchArtwork.disabled).toBe(true);
  expect(queued).toBe(1);
});

it("saves the LDAP access checks setting from the admin page", async () => {
  history.replaceState(null, "", "/admin#server");
  let server = { registration_open: true, online_artwork: false, background_paused: false, ldap_access_checks: true };
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    switch (apiPath(url)) {
      case "auth/session": return json({ ...profile, is_admin: true });
      case "admin/settings":
        if (init?.method === "PUT") Object.assign(server, JSON.parse(String(init.body)));
        return json(server);
      default: return json({});
    }
  }));
  render(<App />);
  const toggle = await screen.findByRole<HTMLInputElement>("checkbox", { name: /LDAP access checks/ });
  expect(toggle.checked).toBe(true);
  // Another tab changed all three unrelated switches after this page loaded.
  Object.assign(server, { registration_open: false, online_artwork: true, background_paused: true });
  fireEvent.click(toggle);
  fireEvent.click(screen.getByRole("button", { name: "Save settings" }));
  await screen.findByText("Server settings saved.");
  expect(server).toEqual({ registration_open: false, online_artwork: true, background_paused: true, ldap_access_checks: false });
  expect(screen.getByRole<HTMLInputElement>("checkbox", { name: /Online artwork/ }).checked).toBe(true);
  expect(toggle.checked).toBe(false);
});

it("shows how much artwork was checked and how many lookups are retrying", async () => {
  history.replaceState(null, "", "/admin#server");
  let stopped = false;
  const writes: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    switch (apiPath(url)) {
      case "auth/session": return json({ ...profile, is_admin: true });
      case "admin/settings": return json({ registration_open: true, online_artwork: true, background_paused: false, ldap_access_checks: true });
      case "admin/artwork":
        if (init?.method === "POST" || init?.method === "DELETE") {
          writes.push(init.method);
          stopped = init.method === "DELETE";
        }
        return json({ scan_id: 1, paused: stopped, libraries_to_scan: 0, due_libraries: 0,
          failed_libraries: 0, issue: "", provider_issue: "musicbrainz.org HTTP 503",
          total: 10, ready: 4, missing: 3, pending: 1, retrying: 2, skipped: 0 });
      default: return json({});
    }
  }));
  render(<App />);
  const progress = await screen.findByRole("progressbar", { name: "7 of 10 artwork items checked" }) as HTMLProgressElement;
  expect(progress.value).toBe(7);
  expect(progress.max).toBe(10);
  expect(screen.getByText("4 ready · 3 no match · 1 queued · 2 retrying")).toBeTruthy();
  expect(screen.getByText(/Waiting for an artwork provider \(musicbrainz.org HTTP 503\)/)).toBeTruthy();
  expect(screen.getByText("Fetching artwork…")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Stop fetch" }));
  await screen.findByText("Artwork fetching stopped. Resume to continue the existing queue.");
  expect(progress.value).toBe(7);
  fireEvent.click(screen.getByRole("button", { name: "Resume fetch" }));
  await screen.findByRole("button", { name: "Stop fetch" });
  expect(writes).toEqual(["DELETE", "POST"]);
});

it("does not load admin data for a signed-in member at the admin URL", async () => {
  history.replaceState(null, "", "/admin");
  const fetcher = vi.fn(async (input: string) => {
    expect(apiPath(input)).toBe("auth/session");
    return json(profile);
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByRole("heading", { name: "Access denied" });
  expect(screen.queryByRole("navigation", { name: "Administration navigation" })).toBeNull();
  expect(fetcher).toHaveBeenCalledOnce();
});

it("keeps album identity when opening an album’s history", async () => {
  const original = historyPage.items.find((row: { album: string | null }) => row.album === "Night Index");
  const key = JSON.stringify(["Night Index", original.album_artists ?? original.artists]);
  const scope = new URLSearchParams({ album: key, title: "Night Index" });
  history.replaceState(null, "", "/#history?" + scope);
  const queries: URLSearchParams[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    if (path !== "listens") return json(defaults[path]);
    queries.push(new URL(url, "http://localhost").searchParams);
    return json({ ...historyPage, items: [original] });
  }));
  render(<App />);
  await screen.findByText(original.title);
  expect(queries[0].get("album")).toBe(key);
  expect(queries[0].get("start_date")).toBeTruthy();
});

it("edits a play and requires confirmation before deleting it", async () => {
  history.replaceState(null, "", "/#history");
  const original: Listen = historyPage.items[0];
  let items = [original];
  const writes: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = apiPath(url);
    if (path === "listens") return json({ ...historyPage, items });
    if (path !== "history/listen") return json(defaults[path]);
    expect(new URL(url, "http://localhost").searchParams.get("id")).toBe(original.id);
    writes.push(init!.method!);
    if (init?.method === "PUT") {
      const correction = JSON.parse(String(init.body));
      expect(correction).toMatchObject({ title: "Fixed title", artists: original.artists, played_at: original.played_at.replace("Z", ".000Z") });
      items = [{ ...original, title: correction.title }];
      return json(items[0]);
    }
    items = [];
    return new Response(null, { status: 204 });
  }));
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: `Edit play of ${original.title}` }));
  let dialog = screen.getByRole("dialog", { name: "Edit play" });
  fireEvent.change(within(dialog).getByLabelText("Track title"), { target: { value: "Fixed title" } });
  fireEvent.click(within(dialog).getByRole("button", { name: "Delete play…" }));
  const confirmation = screen.getByRole("dialog", { name: "Delete this play?" });
  expect(writes).toEqual([]);
  fireEvent.click(within(confirmation).getByRole("button", { name: "Back to edit" }));
  dialog = screen.getByRole("dialog", { name: "Edit play" });
  expect((within(dialog).getByLabelText("Track title") as HTMLInputElement).value).toBe("Fixed title");
  fireEvent.click(within(dialog).getByRole("button", { name: "Save changes" }));
  await screen.findByText("Play updated.");
  fireEvent.click(await screen.findByRole("button", { name: "Edit play of Fixed title" }));
  dialog = screen.getByRole("dialog", { name: "Edit play" });
  fireEvent.click(within(dialog).getByRole("button", { name: "Delete play…" }));
  fireEvent.click(within(screen.getByRole("dialog", { name: "Delete this play?" })).getByRole("button", { name: "Delete play" }));
  await screen.findByText("Play deleted.");
  await screen.findByText("No matching plays");
  expect(writes).toEqual(["PUT", "DELETE"]);
});

it("downloads a history file with the active filters and signed-in account", async () => {
  history.replaceState(null, "", "/#history?q=Harbor&artist=Glass+Harbor");
  const createObjectURL = vi.fn(() => "blob:history-fixture");
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL = createObjectURL;
  });
  const downloads: string[] = [];
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
    downloads.push(this.download);
  });
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = apiPath(url);
    if (path !== "history/export") return json(defaults[path]);
    const params = new URL(url, "http://localhost").searchParams;
    expect(params.get("q")).toBe("Harbor");
    expect(params.get("artist")).toBe("Glass Harbor");
    expect(params.get("start_date")).toBeTruthy();
    expect(params.get("format")).toBe("csv");
    expect(new Headers(init?.headers).get("X-Viewer-Account")).toBe(profile.username);
    return new Response("played_at,title\n", { headers: { "content-type": "text/csv" } });
  }));
  try {
    render(<App />);
    fireEvent.click(await screen.findByRole("button", { name: "Export matching plays as CSV" }));
    await waitFor(() => expect(downloads).toEqual(["listening-history.csv"]));
    expect(createObjectURL).toHaveBeenCalledOnce();
  } finally {
    click.mockRestore();
  }
});

it("searches the library by type and opens the exact song", async () => {
  history.replaceState(null, "", "/#search?q=Night");
  const searches: URLSearchParams[] = [];
  const row = historyPage.items.find((row: { album: string | null }) => row.album === "Night Index");
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    const params = new URL(url, "http://localhost").searchParams;
    if (path === "library/search") {
      searches.push(params);
      const items = params.get("kind") === "albums"
        ? [{ name: row.album, artists: row.artists, plays: 1, listen_id: row.id }]
        : params.get("kind") === "tracks"
          ? [{ name: row.title, artists: row.artists, plays: 3, listen_id: row.id, album: row.album }]
          : [];
      return json({ items, next_offset: null });
    }
    if (path === "library/profile") {
      expect(JSON.parse(params.get("track")!)).toEqual([row.title, row.artists]);
      return json({ first_played: row.played_at, plays: 1, seconds: 200, known: 1, estimated: 0, album_count: 0,
        albums: [], tracks: [], recent: [row], latest: row });
    }
    return json(defaults[path]);
  }));
  render(<App />);
  const filters = await screen.findByRole("group", { name: "Result type" });
  await screen.findByRole("link", { name: "Night Index album" });
  fireEvent.click(within(filters).getByRole("button", { name: "Songs" }));
  expect(screen.queryByRole("link", { name: "Night Index album" })).toBeNull();
  fireEvent.change(screen.getByLabelText("Sort by"), { target: { value: "name" } });
  const song = await screen.findByRole("link", { name: row.title });
  expect(location.hash).toContain("kind=tracks");
  expect(searches.at(-1)?.get("q")).toBe("Night");
  expect(searches.at(-1)?.get("sort")).toBe("name");
  expect(searches.at(-1)?.has("start_date")).toBe(false);
  fireEvent.click(song);
  await screen.findByRole("heading", { name: row.title });
  expect(screen.getByRole("link", { name: "View listening history" }).getAttribute("href")).toContain("track=");
});

it("keeps profile editing separate from preferences and displays the saved bio", async () => {
  history.replaceState(null, "", "/#settings?section=account");
  vi.stubGlobal("fetch", vi.fn(async (url: string, options?: RequestInit) => {
    const path = apiPath(url);
    if (path === "auth/profile") {
      expect(options?.method).toBe("PUT");
      return json({ ...profile, bio: JSON.parse(String(options?.body)).bio });
    }
    return json(defaults[path]);
  }));
  render(<App />);
  fireEvent.click(await screen.findByRole("link", { name: "View profile" }));
  await screen.findByRole("heading", { name: "View profile" });
  expect(screen.queryByLabelText("Bio")).toBeNull();
  fireEvent.click(screen.getByRole("link", { name: "Edit profile" }));
  const bio = await screen.findByLabelText("Bio");
  fireEvent.change(bio, { target: { value: "Synthetic listener bio" } });
  fireEvent.click(screen.getByRole("button", { name: "Save bio" }));
  await screen.findByText("Bio saved.");
  fireEvent.click(screen.getByRole("link", { name: "Back to profile" }));
  await screen.findByText("Synthetic listener bio");
});

it("finds public usernames in the main search and opens their profiles", async () => {
  history.replaceState(null, "", "/#search?kind=profiles&q=Fixture-Pub");
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    const query = new URL(url, "http://localhost").searchParams;
    if (path === "profiles/directory") {
      expect(query.get("prefix")).toBe("fixture-pub");
      return json({ items: [{ username: "fixture-public", public: true }], next_after: null });
    }
    if (path === "profiles/view") return json({ username: query.get("username"), connections: [], bio: "Synthetic shared bio" });
    if (path === "history/status") return json(emptyHistory);
    return json(defaults[path]);
  }));
  render(<App />);
  const result = await screen.findByRole("link", { name: "fixture-public" });
  expect(screen.queryByRole("link", { name: "People" })).toBeNull();
  fireEvent.click(result);
  await screen.findByRole("heading", { name: "fixture-public" });
  expect(screen.getByText("Synthetic shared bio")).toBeTruthy();
});

it("requires the exact username before deleting the signed-in account", async () => {
  history.replaceState(null, "", "/#settings?section=account");
  const remove = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (url: string, options?: RequestInit) => {
    const path = apiPath(url);
    if (path === "auth/account") {
      remove(options?.method, JSON.parse(String(options?.body)));
      return new Response(null, { status: 204 });
    }
    return json(defaults[path]);
  }));
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: "Delete account" }));
  const dialog = screen.getByRole("dialog", { name: "Delete your account?" });
  const confirm = within(dialog).getByRole<HTMLButtonElement>("button", { name: "Delete account" });
  const username = within(dialog).getByRole("textbox", { name: /Type fixture-listener to confirm/ });
  fireEvent.change(username, { target: { value: "fixture" } });
  expect(confirm.disabled).toBe(true);
  expect(remove).not.toHaveBeenCalled();
  fireEvent.change(username, { target: { value: profile.username } });
  expect(confirm.disabled).toBe(false);
  fireEvent.click(confirm);
  await waitFor(() => expect(remove).toHaveBeenCalledWith("DELETE", { confirmation: profile.username }));
  await screen.findByLabelText("Password");
  expect(location.hash).toBe("");
});

it("finds an individual preference and saves only the sections the listener selects", async () => {
  history.replaceState(null, "", "/#settings");
  vi.stubGlobal("fetch", vi.fn(async (url: string, options?: RequestInit) => {
    const path = apiPath(url);
    if (path === "profiles/visibility" && options?.method === "PUT") {
      const visibility = JSON.parse(String(options.body));
      expect(visibility).toEqual({ public: true, sections: ["followers", "overview"] });
      return json(visibility);
    }
    return json(defaults[path]);
  }));
  render(<App />);
  const search = await screen.findByRole("searchbox", { name: "Search settings" });
  fireEvent.change(search, { target: { value: "show followers" } });
  expect(screen.queryByRole("combobox", { name: "Theme" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Followers Profile privacy" }));
  const followers = screen.getByRole<HTMLInputElement>("checkbox", { name: "Followers" });
  const makePublic = screen.getByRole<HTMLInputElement>("checkbox", { name: /Make my profile public/ });
  await waitFor(() => expect(makePublic.disabled).toBe(false));
  expect(followers.checked).toBe(false);
  expect(makePublic.checked).toBe(false);
  fireEvent.click(followers);
  fireEvent.click(makePublic);
  fireEvent.click(screen.getByRole("checkbox", { name: "Listening overview" }));
  fireEvent.click(screen.getByRole("button", { name: "Save profile privacy" }));
  await screen.findByText("Profile privacy saved.");
  expect(screen.getByRole("link", { name: "View public profile" }).getAttribute("href")).toBe("#people?username=fixture-listener");
});

it("opens a shared profile for a signed-out visitor and handles a private profile link", async () => {
  history.replaceState(null, "", "/#people?username=fixture-public");
  const fetcher = vi.fn(async (url: string) => {
    if (apiPath(url) === "auth/session") return json({}, 401);
    if (apiPath(url) === "profiles/view") {
      const name = new URL(url, "http://localhost").searchParams.get("username");
      return name === "fixture-public"
        ? json({ username: name, connections: [], bio: "Synthetic shared bio" })
        : json({}, 404);
    }
    throw new Error("Unexpected request");
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByRole("heading", { name: "fixture-public" });
  expect(screen.getByText("Synthetic shared bio")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Follow" })).toBeNull();
  expect(screen.queryByRole("heading", { name: "Lifetime listening" })).toBeNull();
  expect(fetcher.mock.calls.map(([url]) => apiPath(url))).toEqual(["auth/session", "profiles/view"]);
  location.hash = "#people?username=fixture-private";
  await screen.findByRole("heading", { name: "Profile unavailable" });
  expect(screen.queryByText("Synthetic shared bio")).toBeNull();
});

it("keeps history preferences usable with an unsupported saved zone and validates corrections", async () => {
  history.replaceState(null, "", "/#settings?section=history");
  const writes: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    const path = apiPath(url);
    if (path !== "settings") return json(defaults[path]);
    if (init?.method === "PUT") writes.push(JSON.parse(String(init.body)).timezone);
    return json({ ...settings, timezone: writes.at(-1) ?? "localtime" });
  }));
  render(<App />);
  await screen.findByText(/Using UTC until/);
  const input = screen.getByLabelText(/Display timezone/);
  const save = screen.getByRole("button", { name: "Save history settings" });
  fireEvent.click(save);
  await screen.findByText(/Enter a timezone supported/);
  expect(writes).toEqual([]);
  fireEvent.change(input, { target: { value: " +02:00 " } });
  fireEvent.click(save);
  await screen.findByText("History settings saved.");
  expect(writes).toEqual(["+02:00"]);
  expect(screen.queryByText(/Using UTC until/)).toBeNull();
});
