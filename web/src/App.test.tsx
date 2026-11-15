// @vitest-environment jsdom
import { it, expect, vi, afterEach } from "vitest";
import {
  render,
  screen,
  fireEvent,
  cleanup,
  waitFor,
} from "@testing-library/react";
import { readFileSync } from "node:fs";
import { parse } from "yaml";
import { resolve } from "node:path";
import App from "./App";
const api = parse(
  readFileSync(resolve(process.cwd(), "../docs/openapi.yaml"), "utf8"),
);
const example = (path: string, key: string) =>
  api.paths["/api/v1/" + path].get.responses["200"].content["application/json"]
    .examples[key].value;
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
it("renders contract counts, null durations/metadata and cached data despite an upstream outage", async () => {
  const range = example("stats/overview", "threeDates").range,
    coverage = example("listens/recent", "recent").coverage;
  const history = {
    ...example("listens/recent", "recent"),
    next_cursor: null,
    range,
  };
  vi.stubGlobal("THEMES", [
    { id: "dark", label: "Signal", mode: "dark", colors: {} },
  ]);
  vi.stubGlobal("applyThemeChoice", () => ({ id: "dark" }));
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string) => {
      const path = new URL(input, "http://localhost").pathname.replace(
        "/api/v1/",
        "",
      );
      const body =
        path === "listens"
          ? history
          : path === "sync/status"
            ? example(path, "retryPending")
            : path === "stats/overview"
              ? example(path, "threeDates")
              : path === "stats/rankings"
                ? example(path, "collaborations")
                : path === "stats/activity"
                  ? example(path, "threeDates")
                  : example("stats/comparison", "zeroBaseline");
      return new Response(JSON.stringify(body), {
        headers: { "content-type": "application/json" },
      });
    }),
  );
  render(<App />);
  expect(
    await screen.findByText("Maloja refresh failed; showing committed history"),
  ).toBeTruthy();
  expect(await screen.findByText("Magnet Kites")).toBeTruthy();
  expect(screen.getByText("Duration unavailable")).toBeTruthy();
  expect(
    screen.getByText("The imported API does not supply genre metadata."),
  ).toBeTruthy();
  expect(document.querySelectorAll("img")).toHaveLength(0);
  const toggle = screen.getByRole("button", {
    name: "Show recorded time in minutes",
  });
  fireEvent.click(toggle);
  expect(
    screen.getByRole("button", { name: "Show recorded time in hours" }),
  ).toBeTruthy();
  await waitFor(() =>
    expect(document.querySelector(".stat-grid")?.textContent).toContain(
      "6minutes",
    ),
  );
  expect(document.querySelector(".stat-grid")?.textContent).toContain(
    "2 listens without duration",
  );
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
