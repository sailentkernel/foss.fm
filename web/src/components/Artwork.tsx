import { useContext, useEffect, useState } from "react";
import { send } from "../api/client";
import type { ArtworkBatch, ArtworkItem, ArtworkOverride } from "../api/client";
import { StudioMode } from "./Preferences";

const empty: ArtworkBatch = { albums: Object.create(null), artists: Object.create(null) };

export function useArtwork(sourceID: string, online: boolean, albumIDs: string[], artists: string[], historyRevision?: number) {
  const studio = useContext(StudioMode);
  const [batch, setBatch] = useState(empty);
  const [revision, setRevision] = useState(0);
  const selection = JSON.stringify([albumIDs, artists]);
  useEffect(() => {
    if (studio) return;
    const [ids, names]: [string[], string[]] = JSON.parse(selection);
    if (!ids.length && !names.length) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    let lastBatch = "";
    let loading = false;
    async function load() {
      loading = true;
      try {
        const groups = Array.from({ length: Math.max(Math.ceil(ids.length / 100), Math.ceil(names.length / 50)) }, (_, index) => ({
          source_id: sourceID,
          album_listen_ids: ids.slice(index * 100, (index + 1) * 100),
          artists: names.slice(index * 50, (index + 1) * 50),
        }));
        const results = await Promise.allSettled(groups.map((group) =>
          send<ArtworkBatch>("artwork/lookup", "POST", group, controller.signal)));
        if (controller.signal.aborted) return;
        const received = results.flatMap(result => result.status === "fulfilled" ? [result.value] : []);
        const incomplete = results.some(result => result.status === "rejected" || result.value.queue_issue);
        if (received.length > 0) {
          const next: ArtworkBatch = {
            albums: Object.assign(Object.create(null), ...received.map(part => part.albums)),
            artists: Object.assign(Object.create(null), ...received.map(part => part.artists)),
          };
          const serialized = JSON.stringify(next);
          if (serialized !== lastBatch) {
            lastBatch = serialized;
            setBatch(previous => {
              const albums = Object.assign(Object.create(null), next.albums);
              const artists = Object.assign(Object.create(null), next.artists);
              results.forEach((result, index) => {
                if (result.status === "fulfilled" && !result.value.queue_issue) return;
                const group = groups[index];
                for (const id of group.album_listen_ids) {
                  if (!albums[id] && previous.albums[id]) albums[id] = previous.albums[id];
                }
                for (const name of group.artists) {
                  if (!artists[name] && previous.artists[name]) artists[name] = previous.artists[name];
                }
              });
              return { albums, artists };
            });
          }
          const items = [...Object.values(next.albums), ...Object.values(next.artists)];
          if (items.some(item => item.state === "pending")) {
            timer = setTimeout(load, 4000);
            return;
          }
          if (items.some(item => item.state === "retrying")) {
            timer = setTimeout(load, 30000);
            return;
          }
        }
        if (incomplete) timer = setTimeout(load, 15000);
      } catch {
        if (!controller.signal.aborted) timer = setTimeout(load, 15000);
      } finally {
        loading = false;
      }
    }
    function onVisibility() {
      if (document.visibilityState === "visible" && !loading) {
        clearTimeout(timer);
        void load();
      }
    }
    document.addEventListener("visibilitychange", onVisibility);
    void load();
    return () => {
      controller.abort();
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [studio, sourceID, online, selection, revision, historyRevision]);
  return { batch: studio ? empty : batch, refresh: () => setRevision((version) => version + 1) };
}

export function ArtworkImage({
  title,
  item,
  large = false,
  kind = "album",
  onImageError,
}: {
  title: string;
  item?: ArtworkItem;
  large?: boolean;
  kind?: "album" | "artist";
  onImageError?: (url: string) => void;
}) {
  const studio = useContext(StudioMode);
  const [failedURL, setFailedURL] = useState<string | null>(null);
  if (studio) return null;
  const src = item?.image_url;
  const className = (large ? " large" : "") + (kind === "artist" ? " artist-artwork" : "");
  if (src && src !== failedURL) {
    return <img className={"artwork-image" + className} src={src} loading="lazy"
      alt={kind === "album" ? `Cover of ${title}` : `Photo of ${title}`}
      onError={() => { setFailedURL(src); onImageError?.(src); }} />;
  }
  const status = item?.state === "pending" || item?.state === "retrying" ? "Looking up artwork" : "Artwork unavailable";
  return (
    <span className={"sleeve-fallback" + className} role="img" aria-label={`${status} for ${title}`} title={status}>
      <b>{title.split(/\s+/).slice(0, 2).map((word) => Array.from(word)[0]).join("")}</b>
      <small>{status}{status === "Looking up artwork" && "…"}</small>
    </span>
  );
}

export function PhotoCredit({ item }: { item?: ArtworkItem }) {
  const studio = useContext(StudioMode);
  if (studio || !item?.image_url || !item.source_url) return null;
  const source = item.source_url.startsWith("https://www.theaudiodb.com/") ? "TheAudioDB"
    : item.source_url.startsWith("https://fanart.tv/") ? "Fanart.tv"
    : item.source_url.startsWith("https://commons.wikimedia.org/") ? "Wikimedia Commons" : "Artwork source";
  return (
    <small className="photo-credit">
      {item.credit && <span>{item.credit} · </span>}
      {item.license && <><a href={item.license_url} target="_blank" rel="noreferrer">{item.license}</a>{" · "}</>}
      <a href={item.source_url} target="_blank" rel="noreferrer">{source}</a>
    </small>
  );
}

const artworkStates: Record<ArtworkItem["state"], string> = {
  pending: "Artwork lookup is queued.",
  ready: "Artwork is available.",
  missing: "foss.fm could not find a confident match with usable artwork.",
  retrying: "The artwork provider is temporarily unavailable.",
  hidden: "Image hidden on this foss.fm instance.",
  disabled: "Online artwork is off.",
};

export function ArtworkEditor({
  title, kind, item, sourceID, onSaved,
}: {
  title: string;
  kind: "album" | "artist";
  item: ArtworkItem;
  sourceID: string;
  onSaved: () => void;
}) {
  const [file, setFile] = useState<File | null>(null);
  const [id, setID] = useState(item.musicbrainz_id);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function change(action: ArtworkOverride["action"]) {
    setBusy(true);
    setError("");
    try {
      const input: ArtworkOverride = { source_id: sourceID, key: item.key, action };
      if (action === "upload" && file) input.image_base64 = await imagePayload(file);
      if (action === "pin") input.musicbrainz_id = id;
      await send("artwork/override", "PUT", input);
      onSaved();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="artwork-editor">
      <ArtworkImage title={title} kind={kind} item={item} large />
      <PhotoCredit item={item} />
      <p>{item.mode === "local" ? "Local image" : artworkStates[item.state]}</p>
      <label>Local image
        <input type="file" accept="image/jpeg,image/png" disabled={busy}
          onChange={(event) => setFile(event.target.files?.[0] ?? null)} />
      </label>
      <button className="settings-button" disabled={busy || !file} onClick={() => void change("upload")}>Upload image</button>
      <label>MusicBrainz {kind === "album" ? "release" : "artist"} ID
        <input value={id} spellCheck={false} disabled={busy}
          onChange={(event) => setID(event.target.value)} />
      </label>
      <button className="settings-button" disabled={busy || !id.trim()} onClick={() => void change("pin")}>Use this ID</button>
      <div className="settings-actions">
        <button className="settings-button" disabled={busy || item.mode === "hidden"} onClick={() => void change("hide")}>Hide image</button>
        <button className="settings-button" disabled={busy} onClick={() => void change("reset")}>Restore automatic artwork</button>
      </div>
      {error && <p role="alert" className="settings-error">{error}</p>}
    </div>
  );
}

function imagePayload(file: File) {
  if (file.size > 2 * 1024 * 1024) throw new Error("Choose an image up to 2 MiB.");
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error("The image could not be read."));
    reader.onload = () => resolve(String(reader.result).split(",")[1]);
    reader.readAsDataURL(file);
  });
}
