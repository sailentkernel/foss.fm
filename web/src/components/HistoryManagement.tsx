import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { exportHistory, send } from "../api/client";
import type { HistoryExportFormat, Listen, ListenCorrection } from "../api/client";
import { Dialog } from "./Details";

export function HistoryExport({ filters }: { filters?: Record<string, string> }) {
  const pending = useRef<AbortController>(null);
  const [working, setWorking] = useState<HistoryExportFormat>();
  const [error, setError] = useState("");
  useEffect(() => () => pending.current?.abort(), []);

  async function download(format: HistoryExportFormat) {
    const controller = new AbortController();
    pending.current = controller;
    setWorking(format);
    setError("");
    try {
      const file = await exportHistory(format, filters ?? {}, controller.signal);
      if (controller.signal.aborted) return;
      const url = URL.createObjectURL(file);
      const link = document.createElement("a");
      link.href = url;
      link.download = `listening-history.${format}`;
      document.body.append(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 30_000);
    } catch (error) {
      if (!controller.signal.aborted) setError((error as Error).message);
    } finally {
      if (!controller.signal.aborted) {
        setWorking(undefined);
        pending.current = null;
      }
    }
  }

  const scope = filters ? "matching plays" : "all listening history";
  return <div className="history-export">
    <div className="settings-actions" role="group" aria-label={`Export ${scope}`}>
      {(["csv", "json"] as const).map(format =>
        <button key={format} type="button" className="settings-button" disabled={!!working}
          aria-label={`Export ${scope} as ${format.toUpperCase()}`} onClick={() => void download(format)}>
          Export {format.toUpperCase()}
        </button>
      )}
    </div>
    {working && <p className="notice" role="status">Preparing {working.toUpperCase()} export…</p>}
    {error && <p className="settings-error" role="alert">{error}</p>}
  </div>;
}

export function ListenEditor({ row, onClose, onChanged }: {
  row: Listen; onClose: () => void; onChanged: (message: string) => void;
}) {
  const [confirming, setConfirming] = useState(false);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const path = "history/listen?" + new URLSearchParams({ id: row.id });

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const text = (name: string) => String(fields.get(name) ?? "");
    const credits = (name: string, original: string[]) => {
      const value = text(name);
      return value === original.join("\n") ? original : value.split("\n").map(name => name.trim()).filter(Boolean);
    };
    const seconds = (name: string) => text(name) === "" ? null : Number(text(name));
    const played = new Date(text("played_at") + "Z");
    if (!Number.isFinite(played.getTime())) {
      setError("Enter a valid played time in UTC.");
      return;
    }
    const correction: ListenCorrection = {
      title: text("title"),
      artists: credits("artists", row.artists),
      album: text("album").trim() || null,
      album_artists: credits("album_artists", row.album_artists ?? []),
      played_at: played.toISOString(),
      duration_seconds: seconds("duration_seconds"),
      track_length_seconds: seconds("track_length_seconds"),
    };
    await change("PUT", correction);
  }

  async function change(method: "PUT" | "DELETE", correction?: ListenCorrection) {
    if (working) return;
    setWorking(true);
    setError("");
    try {
      await send(path, method, correction);
      onChanged(method === "PUT" ? "Play updated." : "Play deleted.");
    } catch (error) {
      setError((error as Error).message);
      setWorking(false);
    }
  }

  return <Dialog title={confirming ? "Delete this play?" : "Edit play"} onClose={onClose} busy={working}>
    {confirming && <>
      <p>Delete the play of <strong>{row.title}</strong> from your listening history?</p>
      <div className="settings-actions">
        <button type="button" className="settings-button" disabled={working} onClick={() => { setConfirming(false); setError(""); }}>Back to edit</button>
        <button type="button" className="settings-button danger" disabled={working} onClick={() => void change("DELETE")}>
          {working ? "Deleting…" : "Delete play"}
        </button>
      </div>
    </>}
    <div hidden={confirming}><form className="source-form listen-editor" onSubmit={event => void save(event)}>
      <label>Track title<input name="title" defaultValue={row.title} required disabled={working} /></label>
      <label>Artists (one per line)<textarea name="artists" rows={2} defaultValue={row.artists.join("\n")} required disabled={working} /></label>
      <label>Album<input name="album" defaultValue={row.album ?? ""} disabled={working} /></label>
      <label>Album artists (one per line)<textarea name="album_artists" rows={2} defaultValue={row.album_artists?.join("\n") ?? ""} disabled={working} /></label>
      <label>Played at (UTC)<input name="played_at" type="datetime-local" step={1} defaultValue={row.played_at.slice(0, 19)} required disabled={working} /></label>
      <div className="listen-editor-times">
        <label>Listened (seconds)<input name="duration_seconds" type="number" step={1} min={0} defaultValue={row.duration_seconds ?? ""} disabled={working} /></label>
        <label>Track length (seconds)<input name="track_length_seconds" type="number" step={1} min={1} defaultValue={row.track_length_seconds ?? ""} disabled={working} /></label>
      </div>
      <div className="settings-actions">
        <button className="settings-button primary" disabled={working}>{working ? "Saving…" : "Save changes"}</button>
        <button type="button" className="settings-button danger" disabled={working} onClick={() => { setConfirming(true); setError(""); }}>
          Delete play…
        </button>
      </div>
    </form></div>
    {error && <p className="settings-error" role="alert">{error}</p>}
  </Dialog>;
}
