import { useEffect, useState } from "react";
import { get, send } from "../api/client";
import type { components } from "../api/schema";

type ArtworkBackfill = components["schemas"]["ArtworkBackfill"];

const activeInterval = 4_000;
const idleInterval = 15_000;

function useArtworkBackfill(enabled: boolean, paused: boolean) {
  const [status, setStatus] = useState<ArtworkBackfill>();
  const [working, setWorking] = useState(false);
  const [pollFailed, setPollFailed] = useState(false);
  const [failure, setFailure] = useState<{
    message: string;
    action: "start" | "resume" | "stop";
    scanID: number;
  }>();

  useEffect(() => {
    if (!enabled || working) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function update() {
      try {
        const progress = await get<ArtworkBackfill>("admin/artwork", {}, controller.signal);
        if (controller.signal.aborted) return;
        setPollFailed(false);
        // A lost response can hide a successful action. Keep genuine failures
        // visible until the server confirms the requested transition.
        setFailure(previous => {
          if (!previous) return;
          const confirmed = previous.action === "stop" ? progress.paused
            : !progress.paused && (previous.action === "resume" || progress.scan_id > previous.scanID);
          return confirmed ? undefined : previous;
        });
        setStatus(progress);
        const slow = paused || progress.paused || progress.failed_libraries ||
          !progress.pending && !progress.libraries_to_scan;
        timer = setTimeout(update, slow ? idleInterval : activeInterval);
      } catch {
        if (controller.signal.aborted) return;
        setPollFailed(true);
        timer = setTimeout(update, idleInterval);
      }
    }
    void update();
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, [enabled, paused, working]);

  async function changeArtwork(method: "POST" | "DELETE") {
    setWorking(true);
    setPollFailed(false);
    setFailure(undefined);
    try {
      setStatus(await send<ArtworkBackfill>("admin/artwork", method, method === "POST" ? {} : undefined));
    } catch (err) {
      setFailure({
        message: (err as Error).message,
        action: method === "DELETE" ? "stop" : status?.paused ? "resume" : "start",
        scanID: status?.scan_id ?? 0,
      });
    } finally {
      setWorking(false);
    }
  }

  const pollError = enabled && pollFailed ? "Could not refresh artwork progress. Retrying automatically." : "";
  return { status, working, changeArtwork, error: enabled && failure?.message, pollError };
}

function storageIssue(status?: ArtworkBackfill) {
  if (status?.issue === "storage_limit") return "Artwork storage has reached its limit. Check the data volume’s free space.";
  if (status?.issue === "store_busy") return "The artwork database is busy. The worker will retry.";
  if (status?.failed_libraries) return "The worker could not access artwork storage. Check the server logs for details.";
  return "";
}

function scanProgress(status: ArtworkBackfill | undefined, enabled: boolean, paused: boolean) {
  const scanning = status?.libraries_to_scan ?? 0;
  const pending = status?.pending ?? 0;
  const retrying = status?.retrying ?? 0;
  const active = scanning > 0 || pending > 0 || retrying > 0;
  const total = status?.total ?? 0;
  const completed = (status?.ready ?? 0) + (status?.missing ?? 0) + (status?.skipped ?? 0);
  const issue = storageIssue(status);
  const waiting = status?.provider_issue ? `Waiting for an artwork provider (${status.provider_issue}). Lookups that need it will retry automatically.`
    : retrying ? "Some lookups are waiting for provider retries." : "";

  function message() {
    if (!enabled) return "Save Online artwork as enabled to start a scan.";
    if (status?.paused) return "Artwork fetching stopped. Resume to continue the existing queue.";
    if (paused && active) return "Paused. Artwork work will resume when background processing is enabled.";
    if (scanning) return `${scanning} ${scanning === 1 ? "library" : "libraries"} waiting or being scanned.`;
    if (pending) return "Fetching artwork…";
    if (waiting) return waiting;
    if (!status?.scan_id || issue) return "";
    return total ? "Scan complete." : "Scan complete. There was no missing artwork to queue.";
  }

  return {
    scanning, pending, retrying, active, total, completed, issue, progress: message(),
    providerNote: enabled && !paused && !status?.paused && (pending || scanning) ? waiting : "",
  };
}

export function ArtworkBackfillControl({ enabled, paused }: { enabled: boolean; paused: boolean }) {
  const { status, working, changeArtwork, error, pollError } = useArtworkBackfill(enabled, paused);
  const { scanning, pending, retrying, active, total, completed, issue, progress, providerNote } =
    scanProgress(status, enabled, paused);
  const canStart = enabled && !working && (status?.paused || (!scanning && !pending) || !!issue);

  return <section aria-labelledby="admin-artwork">
    <div className="admin-section-heading">
      <div>
        <h3 id="admin-artwork">Library artwork</h3>
        <p>Queue missing album covers and artist photos for all active accounts. Local uploads and existing artwork are kept.</p>
      </div>
      <div className="settings-actions">
        <button className="settings-button" disabled={!canStart}
          onClick={() => void changeArtwork("POST")}>
          {status?.paused ? "Resume fetch" : "Fetch all artwork"}
        </button>
        {enabled && active && !status?.paused &&
          <button className="settings-button" disabled={working} onClick={() => void changeArtwork("DELETE")}>Stop fetch</button>}
      </div>
    </div>
    {status?.scan_id ? <div className="artwork-scan-progress">
      {(scanning > 0 || total > 0) && <>
        <label htmlFor="artwork-scan-progress">
          {scanning ? "Finding artwork to fetch" : `${completed.toLocaleString()} of ${total.toLocaleString()} artwork items checked`}
        </label>
        <progress id="artwork-scan-progress" max={Math.max(total, 1)} value={scanning ? undefined : completed} />
      </>}
      {total > 0 && <p>
        {status.ready.toLocaleString()} ready · {status.missing.toLocaleString()} no match · {pending.toLocaleString()} queued · {retrying.toLocaleString()} retrying
        {status.skipped > 0 && ` · ${status.skipped.toLocaleString()} skipped`}
      </p>}
    </div> : null}
    {(progress || issue || error || pollError) && <div className="admin-feedback">
      {progress && <p role="status">{progress}</p>}
      {providerNote && <p>{providerNote}</p>}
      {issue && <p className="settings-error" role="alert">{issue}</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
      {pollError && <p className="settings-error" role="alert">{pollError}</p>}
    </div>}
  </section>;
}
