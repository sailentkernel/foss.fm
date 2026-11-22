import { useEffect, useRef, useState } from "react";
import { importHistory } from "../api/client";
import { fmt } from "./Listening";

const maxBytes = 48 * 1024 * 1024;

function formatOf(file: File) {
  const name = file.name.toLowerCase();
  if (name.endsWith(".sqlite") || name.endsWith(".sqlite3") || name.endsWith(".db")) return "maloja_sqlite";
  if (name.endsWith(".csv") || name.endsWith(".scv")) return "lastfm";
  if (name.endsWith(".json")) return "json";
  if (name.endsWith(".zip")) return "spotify_zip";
}

export function HistoryImportForm({ onImported, account }: { onImported: () => void; account: string }) {
  const field = useRef<HTMLInputElement>(null);
  const pending = useRef<AbortController | null>(null);
  const [files, setFiles] = useState<File[]>([]);
  const [working, setWorking] = useState(false);
  const [progress, setProgress] = useState("");
  const [message, setMessage] = useState("");
  const [errors, setErrors] = useState<string[]>([]);
  useEffect(() => () => pending.current?.abort(), []);

  async function upload() {
    const controller = new AbortController();
    pending.current = controller;
    setWorking(true);
    setErrors([]);
    setMessage("");
    let added = 0, duplicates = 0, skipped = 0;
    let imported = false;
    const failures: string[] = [];
    for (const [index, file] of files.entries()) {
      setProgress(`Importing file ${index + 1} of ${files.length}…`);
      const format = formatOf(file);
      try {
        if (!format) throw new Error("Choose a Maloja SQLite backup or JSON export, Last.fm CSV, or Spotify JSON or ZIP.");
        if (file.size > maxBytes) throw new Error("The file exceeds 48 MiB.");
        const result = await importHistory(file, format, account, controller.signal);
        if (controller.signal.aborted) return;
        added += result.added;
        duplicates += result.duplicates;
        skipped += result.skipped;
        imported = true;
      } catch (error) {
        if (controller.signal.aborted) return;
        failures.push(`${file.name} · ${(error as Error).message}`);
      }
    }
    pending.current = null;
    setProgress("");
    setWorking(false);
    setErrors(failures);
    if (imported) {
      setMessage([
        `Added ${fmt(added)} ${added === 1 ? "play" : "plays"}.`,
        duplicates ? `${fmt(duplicates)} already in your history.` : "",
        skipped ? `Skipped ${fmt(skipped)} ${skipped === 1 ? "row" : "rows"} without a dated music play.` : "",
      ].filter(Boolean).join(" "));
      onImported();
    }
    if (!failures.length) {
      setFiles([]);
      if (field.current) field.current.value = "";
    }
  }

  return <section className="settings-panel" aria-labelledby="import-history-heading">
    <h2 id="import-history-heading">Import listening history</h2>
    <p>Upload <code>malojadb.sqlite</code> from a Maloja backup, a Maloja JSON export, a Last.fm CSV, or a Spotify streaming history JSON or ZIP.</p>
    <form className="source-form" onSubmit={(event) => { event.preventDefault(); void upload(); }}>
      <label>Listening history files
        <input id="import-history-files" ref={field} type="file" accept=".sqlite,.sqlite3,.db,.csv,.scv,.json,.zip" multiple required disabled={!!working}
          onChange={event => {
            setFiles(Array.from(event.target.files ?? []));
            setErrors([]);
            setMessage("");
          }} />
      </label>
      <div className="settings-actions">
        <button className="settings-button primary" disabled={!files.length || !!working}>Import files</button>

      </div>
      {(progress || message) && <p role="status">{progress || message}</p>}
      {!!errors.length && <ul className="settings-error" role="alert">{errors.map((error, index) => <li key={index}>{error}</li>)}</ul>}
    </form>
  </section>;
}
