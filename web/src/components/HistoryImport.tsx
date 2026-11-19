import { useEffect, useRef, useState } from "react";
import { importHistory, send } from "../api/client";
import type { Settings } from "../api/client";
import { fmt } from "./Listening";

const maxBytes = 48 * 1024 * 1024;

function formatOf(file: File) {
  const name = file.name.toLowerCase();
  if (name.endsWith(".csv") || name.endsWith(".scv")) return "lastfm";
  if (name.endsWith(".json")) return "spotify";
  if (name.endsWith(".zip")) return "spotify_zip";
}

export function HistoryImportForm({ settings, onSaved, account }: { settings: Settings; onSaved: (value: Settings) => void; account: string }) {
  const field = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  const [files, setFiles] = useState<File[]>([]);
  const [working, setWorking] = useState<"import" | "switch">();
  const [progress, setProgress] = useState("");
  const [message, setMessage] = useState("");
  const [errors, setErrors] = useState<string[]>([]);
  useEffect(() => () => pending.current?.abort(), []);

  async function upload() {
    const controller = new AbortController();
    pending.current = controller;
    setWorking("import");
    setErrors([]);
    setMessage("");
    let added = 0, duplicates = 0, skipped = 0;
    let next: Settings | undefined;
    const failures: string[] = [];
    for (const [index, file] of files.entries()) {
      setProgress(`Importing file ${index + 1} of ${files.length}…`);
      const format = formatOf(file);
      try {
        if (!format) throw new Error("Choose a Last.fm CSV or a Spotify JSON or ZIP.");
        if (file.size > maxBytes) throw new Error("The file exceeds 48 MiB.");
        const result = await importHistory(file, format, account, controller.signal);
        if (controller.signal.aborted) return;
        added += result.added;
        duplicates += result.duplicates;
        skipped += result.skipped;
        next = result.settings;
      } catch (error) {
        if (controller.signal.aborted) return;
        failures.push(`${file.name} · ${(error as Error).message}`);
      }
    }
    pending.current = null;
    setProgress("");
    setWorking(undefined);
    setErrors(failures);
    if (next) {
      setMessage([
        `Added ${fmt(added)} ${added === 1 ? "play" : "plays"}.`,
        duplicates ? `${fmt(duplicates)} already imported.` : "",
        skipped ? `Skipped ${fmt(skipped)} ${skipped === 1 ? "row" : "rows"} without a dated music play.` : "",
      ].filter(Boolean).join(" "));
      onSaved(next);
    }
    if (!failures.length) {
      setFiles([]);
      if (field.current) field.current.value = "";
    }
  }

  async function open(source: "files" | "maloja") {
    setWorking("switch");
    setErrors([]);
    try {
      onSaved(await send<Settings>("history/source", "PUT", { source }));
    } catch (error) {
      setErrors([(error as Error).message]);
    } finally {
      setWorking(undefined);
    }
  }

  const target = settings.source_kind === "files"
    ? settings.has_maloja_source ? "maloja" : undefined
    : settings.has_file_history ? "files" : undefined;

  return <section className="settings-panel" aria-labelledby="import-history-heading">
    <h2 id="import-history-heading">Import listening history</h2>
    <p>Choose a Last.fm scrobbles CSV or a Spotify streaming history JSON or ZIP. Imported plays belong to this Viewer account.</p>
    <form className="source-form" onSubmit={(event) => { event.preventDefault(); void upload(); }}>
      <label>Listening history files
        <input ref={field} type="file" accept=".csv,.scv,.json,.zip" multiple required disabled={!!working}
          onChange={event => {
            setFiles(Array.from(event.target.files ?? []));
            setErrors([]);
            setMessage("");
          }} />
      </label>
      <div className="settings-actions">
        <button className="settings-button primary" disabled={!files.length || !!working}>Import files</button>
        {target && <button type="button" className="settings-button" disabled={!!working}
          onClick={() => void open(target)}>{target === "files" ? "Open imported history" : "Switch to Maloja"}</button>}
      </div>
      {(progress || message) && <p role="status">{progress || message}</p>}
      {!!errors.length && <ul className="settings-error" role="alert">{errors.map((error, index) => <li key={index}>{error}</li>)}</ul>}
    </form>
  </section>;
}
