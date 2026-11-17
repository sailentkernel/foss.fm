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
import type { Settings } from "./api/client";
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
  configured: true,
  source_id: example("sync/status", "idle").source_id,
  source_url: "http://music.fixture",
  source_timezone: "UTC",
  import_start_date: null,
  online_artwork: false,
  sync_interval_seconds: 600,
  has_basic_auth: false,
};
const range = example("stats/overview", "threeDates").range;
const historyPage = { ...example("listens/recent", "recent"), next_cursor: null, range };
const profile = { username: "fixture-listener", has_avatar: false, avatar_version: 0, is_admin: false };
const defaults: Record<string, unknown> = {
  "auth/session": profile,
  "settings": settings,
  "stats/overview": example("stats/overview", "threeDates"),
  "stats/rankings": example("stats/rankings", "collaborations"),
  "stats/activity": example("stats/activity", "threeDates"),
  "stats/comparison": example("stats/comparison", "zeroBaseline"),
  "sync/status": example("sync/status", "idle"),
  "listens": historyPage,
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
it("renders contract counts, null durations/metadata and cached data despite an upstream outage", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const path = apiPath(input);
      return json(path === "sync/status" ? example(path, "retryPending") : defaults[path]);
    }),
  );
  render(<App />);
  expect(
    await screen.findByText("Maloja refresh failed; showing committed history"),
  ).toBeTruthy();
  expect(await screen.findByText("Magnet Kites")).toBeTruthy();
  expect(screen.getByText("Duration unavailable")).toBeTruthy();
  expect(within(screen.getByRole("region", { name: "Listening summary" })).getAllByRole("link")).toHaveLength(2);
  expect(document.querySelectorAll("img")).toHaveLength(0);
  const toggle = screen.getByRole("button", {
    name: "Show listening time in minutes",
  });
  fireEvent.click(toggle);
  expect(
    screen.getByRole("button", { name: "Show listening time in hours" }),
  ).toBeTruthy();
  await waitFor(() =>
    expect(document.querySelector(".stat-grid")?.textContent).toContain(
      "6 min",
    ),
  );
  expect(document.querySelector(".stat-grid")?.textContent).toContain(
    "2 listens without duration",
  );
});

it("tests and saves a blank installation, then opens history during backfill", async () => {
  let firstWindowDone = false;
  const fetcher = vi.fn(async (input: string, init?: RequestInit) => {
    const path = apiPath(input);
    if (path === "settings/test") {
      expect(JSON.parse(String(init?.body))).toEqual({ source_url: settings.source_url });
      return json({ has_scrobbles: false });
    }
    if (path === "settings") {
      if (init?.method !== "PUT") return json({ ...settings, configured: false, source_url: "", source_id: "" });
      expect(JSON.parse(String(init.body))).toMatchObject({ source_url: settings.source_url, import_start_date: null });
      return json(settings);
    }
    if (path === "sync/status") return json(firstWindowDone
      ? { ...example(path, "idle"), backfill_pending: true }
      : example(path, "syncing"));
    return json(defaults[path]);
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByRole("heading", { name: "Connect to Maloja" });
  fireEvent.change(screen.getByLabelText("Maloja server URL"), { target: { value: settings.source_url } });
  expect(screen.getByText(/Oldest day to import/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
  await screen.findByText("Maloja is ready. The scrobbles endpoint returned an empty history.");
  fireEvent.click(screen.getByRole("button", { name: "Save and import" }));
  expect((await screen.findByRole("progressbar")).hasAttribute("value")).toBe(false);
  await screen.findByText("Import window 2026-02-08 through 2026-02-13");
  expect(screen.queryByText("Magnet Kites")).toBeNull();
  firstWindowDone = true;
  await screen.findByText("Older history is still being imported.", {}, { timeout: 2500 });
  await screen.findByText("Magnet Kites");
  expect(screen.queryByRole("progressbar")).toBeNull();
});

it("requests a server-side sync and refreshes when the committed revision changes", async () => {
  let requested = false;
  const fetcher = vi.fn(async (input: string, init?: RequestInit) => {
    const path = apiPath(input);
    if (path === "sync/run") {
      expect(init?.method).toBe("POST");
      requested = true;
      return json({ status: "accepted" }, 202);
    }
    if (requested && path === "sync/status") return json({ ...example(path, "idle"), data_revision: 3 });
    if (requested && path === "listens") return json({
      ...historyPage,
      items: [{ ...historyPage.items[0], title: "Paper Satellites (Edit)" }],
    });
    return json(defaults[path]);
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByText("Magnet Kites");
  fireEvent.click(screen.getByRole("button", { name: /Maloja source/ }));
  fireEvent.click(screen.getByRole("button", { name: "Sync now" }));
  await screen.findByText("Paper Satellites (Edit)");
  expect(requested).toBe(true);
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
  expect(document.querySelector(".stat-grid")).toBeNull();
  expect(document.body.textContent).not.toContain("In Rainbows");
});

it("defaults to Lifetime, keeps the week chart bounded, and switches to a recent timeframe", async () => {
  const overviewRanges: URLSearchParams[] = [];
  const chartRanges: URLSearchParams[] = [];
  const comparisons = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    const params = new URL(url, "http://localhost").searchParams;
    if (path === "sync/status") return json({
      ...defaults[path] as object,
      coverage: { covered_from: "2022-01-01T00:00:00Z", covered_to: "2026-02-14T12:00:00Z" },
    });
    if (path === "stats/activity") chartRanges.push(params);
    if (path === "stats/comparison") comparisons();
    if (path === "stats/overview") {
      overviewRanges.push(params);
      return json({
        range,
        totals: { plays: 2, unique_artists: 1, unique_tracks: 2, known_duration_seconds: 0,
          plays_with_duration: 0, plays_without_duration: 2, estimated_duration_seconds: 180, plays_with_estimated_duration: 1 },
      });
    }
    return json(defaults[path]);
  }));
  render(<App />);
  const timeframe = await screen.findByRole<HTMLSelectElement>("combobox", { name: "Timeframe" });
  expect(timeframe.value).toBe("lifetime");
  await screen.findByText("Listening time");
  expect(document.querySelector(".time-stat")?.textContent).toContain("≈ 0 h 3 min");
  expect(screen.getByText(/1 estimated from track length · 1 listen without duration/)).toBeTruthy();
  expect(overviewRanges[0].get("start_date")).toBe("2022-01-01");
  expect(overviewRanges[0].get("end_date")).toBe("2026-02-15");
  expect(chartRanges[0].get("start_date")).toBe("2026-02-08");
  expect(comparisons).not.toHaveBeenCalled();
  fireEvent.change(timeframe, { target: { value: "week" } });
  await waitFor(() => expect(comparisons).toHaveBeenCalledOnce());
  const last = overviewRanges.at(-1)!;
  expect(Date.parse(last.get("end_date")!) - Date.parse(last.get("start_date")!)).toBe(7 * 86400000);
  fireEvent.change(timeframe, { target: { value: "custom" } });
  expect(screen.getByLabelText("From (inclusive)")).toBeTruthy();
});

it("keeps Viewer behind sign-in and opens setup after registration", async () => {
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
        return json({ ...settings, configured: false, source_url: "", source_id: "" });
      case "auth/logout":
        authenticated = false;
        return new Response(null, { status: 204 });
      default:
        throw new Error("Unexpected request");
    }
  });
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  await screen.findByRole("heading", { name: "Sign in to Viewer" });
  expect(fetcher.mock.calls.map(([input]) => apiPath(input))).toEqual(["auth/session"]);
  location.hash = "#register";
  await screen.findByRole("heading", { name: "Create your account" });
  fireEvent.change(screen.getByLabelText(/Username/), { target: { value: profile.username } });
  fireEvent.change(screen.getByLabelText(/Password/), { target: { value: "Synthetic passphrase for registration" } });
  fireEvent.click(screen.getByRole("button", { name: "Create account" }));
  await screen.findByRole("heading", { name: "Connect to Maloja" });
  fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
  await screen.findByRole("heading", { name: "Sign in to Viewer" });
  expect(screen.queryByRole("heading", { name: "Connect to Maloja" })).toBeNull();
});

it("shows a not-found page at an unknown URL without loading account data", () => {
  history.replaceState(null, "", "/missing-page");
  const fetcher = vi.fn();
  vi.stubGlobal("fetch", fetcher);
  render(<App />);
  expect(screen.getByRole("heading", { name: "Page not found" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "Back to Viewer" }).getAttribute("href")).toBe("/");
  expect(fetcher).not.toHaveBeenCalled();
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
  const anotherEdition = {
    ...original, id: "another-edition", title: "A different recording",
    artists: ["Another Artist"], album_artists: ["Another Artist"],
  };
  const key = JSON.stringify(["Night Index", original.album_artists ?? original.artists]);
  const scope = new URLSearchParams({ album: key, title: "Night Index" });
  history.replaceState(null, "", "/#history?" + scope);
  const queries: URLSearchParams[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    if (path !== "listens") return json(defaults[path]);
    queries.push(new URL(url, "http://localhost").searchParams);
    return json({ ...historyPage, items: [original, anotherEdition] });
  }));
  render(<App />);
  await screen.findByText(original.title);
  expect(screen.queryByText(anotherEdition.title)).toBeNull();
  expect(queries[0].get("q")).toBe("Night Index");
  expect(queries[0].get("start_date")).toBeTruthy();
});

it("searches all imported history and preserves the result type in the URL", async () => {
  history.replaceState(null, "", "/#search?q=Glass+Harbor");
  const searches: URLSearchParams[] = [];
  vi.stubGlobal("fetch", vi.fn(async (url: string) => {
    const path = apiPath(url);
    if (path !== "listens") return json(defaults[path]);
    searches.push(new URL(url, "http://localhost").searchParams);
    return json(historyPage);
  }));
  render(<App />);
  const filters = await screen.findByRole("group", { name: "Result type" });
  await screen.findByRole("link", { name: "Night Index album" });
  fireEvent.click(within(filters).getByRole("button", { name: "Artists" }));
  expect(screen.queryByRole("link", { name: "Night Index album" })).toBeNull();
  expect(location.hash).toContain("kind=artists");
  expect(searches[0].get("q")).toBe("Glass Harbor");
  expect(searches[0].has("start_date")).toBe(false);
});
