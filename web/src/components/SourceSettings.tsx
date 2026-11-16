import { useState } from "react";
import { send } from "../api/client";
import type { BasicAuth, Settings, SettingsInput, SyncStatus } from "../api/client";
import { localTimestamp } from "../model";

export function SourceForm({
  settings,
  onSaved,
}: {
  settings: Settings;
  onSaved: (value: Settings) => void;
}) {
  const [url, setURL] = useState(settings.source_url);
  const [zone, setZone] = useState(settings.source_timezone);
  const [start, setStart] = useState(settings.import_start_date ?? "");
  const [interval, setInterval] = useState(String(settings.sync_interval_seconds));
  const [basicUser, setBasicUser] = useState("");
  const [basicPassword, setBasicPassword] = useState("");
  const [clearAuth, setClearAuth] = useState(false);
  const [online, setOnline] = useState(settings.online_artwork);
  const [working, setWorking] = useState<"test" | "save" | null>(null);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  function credentials(): { basic_auth?: BasicAuth } {
    if (clearAuth) return { basic_auth: { username: "", password: "" } };
    if (basicUser || basicPassword) return { basic_auth: { username: basicUser, password: basicPassword } };
    return {};
  }

  async function test() {
    setWorking("test");
    setMessage("");
    setError("");
    try {
      const result = await send<{ has_scrobbles: boolean }>("settings/test", "POST", {
        source_url: url,
        ...credentials(),
      });
      setMessage(result.has_scrobbles
        ? "Maloja is ready and its scrobbles endpoint is readable."
        : "Maloja is ready. The scrobbles endpoint returned an empty history.");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setWorking(null);
    }
  }

  async function save() {
    setWorking("save");
    setMessage("");
    setError("");
    const input: SettingsInput = {
      source_url: url,
      source_timezone: zone,
      import_start_date: start || null,
      online_artwork: online,
      sync_interval_seconds: Number(interval),
      ...credentials(),
    };
    try {
      const saved = await send<Settings>("settings", "PUT", input);
      setURL(saved.source_url);
      setZone(saved.source_timezone);
      setInterval(String(saved.sync_interval_seconds));
      setBasicUser("");
      setBasicPassword("");
      setClearAuth(false);
      setMessage("Settings saved.");
      onSaved(saved);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setWorking(null);
    }
  }

  return (
    <form className="source-form" onSubmit={(event) => { event.preventDefault(); void save(); }}>
      <label>
        Maloja server URL
        <input type="url" placeholder="http://maloja.local:42010" value={url}
          onChange={(event) => { setURL(event.target.value); setMessage(""); setError(""); }}
          autoComplete="url" spellCheck={false} required disabled={!!working} />
      </label>
      <label>
        Import history from
        <input type="date" min="0001-01-01" max="9999-12-31" value={start}
          onChange={(event) => setStart(event.target.value)} disabled={!!working} />
        <small>Oldest day to import. Leave blank to import all available Maloja history.</small>
      </label>
      <label>
        Maloja source timezone
        <input value={zone} placeholder="Europe/Helsinki" spellCheck={false}
          onChange={(event) => setZone(event.target.value)} required disabled={!!working} />
        <small>Match the server’s timezone. Use UTC, a name such as Europe/Helsinki, or an offset such as +02:00.</small>
      </label>
      <label>
        Automatic sync interval
        <select value={interval} disabled={!!working} onChange={(event) => setInterval(event.target.value)}>
          {!["60", "300", "600", "900", "1800", "3600", "21600", "43200", "86400"].includes(interval) &&
            <option value={interval}>{interval} seconds</option>}
          <option value="60">Every minute</option>
          <option value="300">Every 5 minutes</option>
          <option value="600">Every 10 minutes</option>
          <option value="900">Every 15 minutes</option>
          <option value="1800">Every 30 minutes</option>
          <option value="3600">Every hour</option>
          <option value="21600">Every 6 hours</option>
          <option value="43200">Every 12 hours</option>
          <option value="86400">Every day</option>
        </select>
      </label>
      <details className="source-auth">
        <summary>Maloja HTTP Basic credentials {settings.has_basic_auth && "· Saved"}</summary>
        <label>
          Maloja username
          <input value={basicUser} onChange={(event) => setBasicUser(event.target.value)}
            autoComplete="off" maxLength={256} disabled={!!working || clearAuth} />
        </label>
        <label>
          Maloja password
          <input type="password" value={basicPassword} onChange={(event) => setBasicPassword(event.target.value)}
            autoComplete="off" maxLength={1024} disabled={!!working || clearAuth} />
        </label>
        <small>For HTTPS servers that require HTTP Basic authentication. Leave both fields blank to keep any saved credentials for this source.</small>
        {settings.has_basic_auth && <label className="artwork-toggle">
          <input type="checkbox" checked={clearAuth} onChange={(event) => setClearAuth(event.target.checked)} disabled={!!working} />
          <span>Remove saved credentials</span>
        </label>}
      </details>
      <label className="artwork-toggle">
        <input type="checkbox" checked={online} disabled={!!working}
          onChange={(event) => setOnline(event.target.checked)} />
        <span>
          Online artwork
          <small>Viewer uses artwork from your Maloja server first. If unavailable, Viewer may send album titles, credits, artist names, or public IDs to MusicBrainz, Cover Art Archive, Wikidata, and Wikimedia Commons. Cached and uploaded images are available with this setting off.</small>
        </span>
      </label>
      <div className="settings-actions">
        <button className="settings-button" type="button" disabled={!url.trim() || !!working}
          onClick={() => void test()}>
          {working === "test" ? "Testing…" : "Test connection"}
        </button>
        <button className="settings-button primary" disabled={!!working}>
          {working === "save" ? "Saving…" : settings.configured ? "Save settings" : "Save and import"}
        </button>
      </div>
      {message && <p role="status">{message}</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
    </form>
  );
}

export function SyncDetails({
  status,
  error,
  zone,
  refresh,
}: {
  status: SyncStatus | null;
  error: string;
  zone: string;
  refresh: () => void;
}) {
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState("");
  async function syncNow() {
    setWorking(true);
    setMessage("");
    try {
      await send("sync/run", "POST", {});
    } catch (err) {
      setMessage((err as Error).message);
    } finally {
      setWorking(false);
      refresh();
    }
  }
  const time = (value: string) => localTimestamp(value, zone);
  const window = status?.active_window;
  const coverage = status?.coverage;
  const backfilling = window?.kind === "backfill";
  const running = status?.state === "syncing" && !backfilling;
  return (
    <div className="sync-details">
      <div className="sync-line">
        <strong>
          {status?.state === "error"
            ? coverage?.covered_from
              ? "Maloja refresh failed; showing committed history"
              : "Import failed; waiting to retry"
            : status?.state === "syncing"
              ? "Import in progress"
              : coverage?.covered_from
                ? "Imported listening history"
                : "Waiting for the first import"}
        </strong>
        <button className="settings-button" disabled={working || status?.manual_queued || running}
          onClick={() => void syncNow()}>
          {working ? "Requesting sync…" : status?.manual_queued ? "Sync queued" : running ? "Sync running" : "Sync now"}
        </button>
      </div>
      {window && <span>{window.kind === "backfill" ? "Backfill" : "Import window"} {window.from_date} through {window.until_date}</span>}
      <span>Last successful sync {status?.last_success_at ? time(status.last_success_at) : "—"}</span>
      {coverage?.covered_from && coverage.covered_to && (
        <span>Scanned {time(coverage.covered_from)} through {time(coverage.covered_to)} ({zone})</span>
      )}
      {status?.last_error && <span role="status">{status.last_error.message}</span>}
      {status?.retry_at && <span>Next retry {time(status.retry_at)}</span>}
      {status?.backfill_pending && coverage?.covered_from && (
        <span>Older history is still being imported.</span>
      )}
      {error && <span className="settings-error" role="alert">{error}</span>}
      {message && <span role="status">{message}</span>}
    </div>
  );
}
