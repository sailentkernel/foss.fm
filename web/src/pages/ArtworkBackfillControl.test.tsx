// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { ArtworkBackfillControl } from "./ArtworkBackfillControl";

const running = {
  scan_id: 3, paused: false, libraries_to_scan: 0, due_libraries: 1, failed_libraries: 0,
  issue: "", provider_issue: "", total: 2, ready: 1, pending: 1, skipped: 0, retrying: 0, missing: 0,
};

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it("keeps progress during a failed poll, backs off and clears the warning on recovery", async () => {
  vi.useFakeTimers();
  const fetcher = vi.fn()
    .mockResolvedValueOnce(Response.json(running))
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(Response.json({ ...running, pending: 0, ready: 2 }));
  vi.stubGlobal("fetch", fetcher);

  render(<ArtworkBackfillControl enabled paused={false} />);
  const advance = async (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });
  await advance(0);
  expect(screen.getByText("Fetching artwork…")).toBeTruthy();
  await advance(4000);
  expect(screen.getByRole("alert").textContent).toContain("Retrying automatically");
  expect(screen.getByRole("progressbar").getAttribute("value")).toBe("1");
  await advance(14999);
  expect(fetcher).toHaveBeenCalledTimes(2);
  await advance(1);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByText("Scan complete.")).toBeTruthy();
});

it("ignores a late poll after Stop fetch and cancels polling when artwork is disabled", async () => {
  let resolvePoll!: (response: Response) => void;
  const late = new Promise<Response>(resolve => { resolvePoll = resolve; });
  const stopped = { ...running, paused: true };
  const fetcher = vi.fn()
    .mockResolvedValueOnce(Response.json(running))
    .mockReturnValueOnce(late)
    .mockResolvedValueOnce(Response.json(stopped))
    .mockResolvedValueOnce(Response.json(stopped));
  vi.stubGlobal("fetch", fetcher);

  const view = render(<ArtworkBackfillControl enabled paused={false} />);
  await screen.findByText("Fetching artwork…");
  view.rerender(<ArtworkBackfillControl enabled paused />);
  const poll = fetcher.mock.calls[1][1].signal;
  fireEvent.click(screen.getByRole("button", { name: "Stop fetch" }));
  await screen.findByRole("button", { name: "Resume fetch" });
  expect(poll.aborted).toBe(true);
  expect(fetcher.mock.calls[2][1].method).toBe("DELETE");
  await act(async () => { resolvePoll(Response.json(running)); });
  expect(screen.getByRole("button", { name: "Resume fetch" })).toBeTruthy();
  view.rerender(<ArtworkBackfillControl enabled={false} paused />);
  expect(fetcher.mock.calls[3][1].signal.aborted).toBe(true);
  expect(screen.getByText("Save Online artwork as enabled to start a scan.")).toBeTruthy();
});

it("allows new discovery while preserving the stop control for deferred retries", async () => {
  const waiting = { ...running, pending: 0, retrying: 1, due_libraries: 0 };
  const scanning = { ...waiting, scan_id: 4, libraries_to_scan: 1 };
  const fetcher = vi.fn().mockResolvedValueOnce(Response.json(waiting))
    .mockResolvedValueOnce(Response.json(scanning)).mockResolvedValueOnce(Response.json(scanning));
  vi.stubGlobal("fetch", fetcher);
  render(<ArtworkBackfillControl enabled paused={false} />);
  await screen.findByText(/waiting for provider retries/);
  expect(screen.getByRole("button", { name: "Stop fetch" })).toBeTruthy();
  const start = screen.getByRole<HTMLButtonElement>("button", { name: "Fetch all artwork" });
  expect(start.disabled).toBe(false);
  fireEvent.click(start);
  await screen.findByText(/1 library waiting/);
  expect(fetcher.mock.calls[1][1].method).toBe("POST");
  expect(start.disabled).toBe(true);
});

it("reconciles a lost start response when a poll confirms the scan", async () => {
  const done = { ...running, pending: 0, ready: 2 };
  const fetcher = vi.fn().mockResolvedValueOnce(Response.json(done))
    .mockRejectedValueOnce(new Error("Lost response"))
    .mockResolvedValueOnce(Response.json({ ...running, scan_id: 4 }));
  vi.stubGlobal("fetch", fetcher);
  render(<ArtworkBackfillControl enabled paused={false} />);
  await screen.findByText("Scan complete.");
  fireEvent.click(screen.getByRole("button", { name: "Fetch all artwork" }));
  await screen.findByText("Fetching artwork…");
  expect(screen.queryByRole("alert")).toBeNull();
});

it("reports polling failures independently and clears a stop error only on confirmation", async () => {
  vi.useFakeTimers();
  const fetcher = vi.fn().mockResolvedValueOnce(Response.json(running))
    .mockRejectedValueOnce(new Error("Stop failed"))
    .mockRejectedValueOnce(new Error("Offline"))
    .mockResolvedValueOnce(Response.json(running))
    .mockResolvedValueOnce(Response.json({ ...running, paused: true }));
  vi.stubGlobal("fetch", fetcher);
  render(<ArtworkBackfillControl enabled paused={false} />);
  const advance = async (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms); });
  await advance(0);
  fireEvent.click(screen.getByRole("button", { name: "Stop fetch" }));
  await advance(0);
  expect(screen.getByText("Stop failed")).toBeTruthy();
  expect(screen.getByText(/Retrying automatically/)).toBeTruthy();
  await advance(15000);
  expect(screen.getByRole("alert").textContent).toBe("Stop failed");
  await advance(4000);
  expect(screen.getByRole("button", { name: "Resume fetch" })).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
});
