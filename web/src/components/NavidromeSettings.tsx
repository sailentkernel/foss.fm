import { useEffect, useRef, useState } from "react";
import { get, send } from "../api/client";
import type { ListenBrainzKey, ListenBrainzToken } from "../api/client";
import { Icon } from "./Shell";

const keysPath = "listenbrainz/tokens";

export function NavidromeSettings({ receiverURL }: { receiverURL: string }) {
  const [keys, setKeys] = useState<ListenBrainzKey[]>();
  const [generating, setGenerating] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [attempt, setAttempt] = useState(0);
  const generation = useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    get<ListenBrainzKey[]>(keysPath, {}, controller.signal).then(result => {
      if (!controller.signal.aborted) setKeys(result);
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setError(error.message);
    });
    return () => {
      controller.abort();
      generation.current?.abort();
    };
  }, [attempt]);

  async function generateKey() {
    if (generation.current) return;
    const controller = new AbortController();
    generation.current = controller;
    setGenerating(true);
    setError("");
    setMessage("");
    try {
      const key = await send<ListenBrainzKey>(keysPath, "POST", undefined, controller.signal);
      if (controller.signal.aborted) return;
      setKeys(current => [key, ...(current ?? [])]);
      setMessage("API key generated.");
    } catch (error) {
      if (!controller.signal.aborted) setError((error as Error).message);
    } finally {
      if (!controller.signal.aborted) setGenerating(false);
      generation.current = null;
    }
  }

  return <section className="settings-panel" aria-labelledby="navidrome-heading">
    <h2 id="navidrome-heading">Navidrome</h2>
    <p>Set <code>ND_LISTENBRAINZ_BASEURL</code> on your Navidrome server to the URL below and restart Navidrome.
      In your Navidrome user settings, enable <strong>Scrobble to ListenBrainz</strong> and paste your foss.fm API key.</p>
    <div className="source-form">
      <label>ListenBrainz base URL
        <input id="navidrome-url" type="url" value={receiverURL} readOnly onFocus={event => event.currentTarget.select()} />
      </label>
      <h3>API keys</h3>
      <div id="navidrome-key" className="settings-actions">
        {keys === undefined && error
          ? <button type="button" className="settings-button" onClick={() => setAttempt(value => value + 1)}>Retry</button>
          : <button type="button" className="settings-button primary" disabled={!keys || generating} onClick={() => void generateKey()}>
            {generating ? "Generating…" : "Generate API key"}
          </button>}
      </div>
      {keys === undefined && !error && <p role="status">Loading API keys…</p>}
      {keys?.length === 0 && <p>You haven’t generated any API keys yet.</p>}
      {!!keys?.length && <ul className="api-key-list" role="list" aria-label="API keys">
        {keys.map(key => <APIKeyRow key={key.id} item={key} onDeleted={() => {
          setKeys(current => current?.filter(other => other.id !== key.id));
          setMessage("API key deleted.");
        }} />)}
      </ul>}
      {message && <p role="status">{message}</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
    </div>
  </section>;
}

function APIKeyRow({ item, onDeleted }: { item: ListenBrainzKey; onDeleted: () => void }) {
  const [token, setToken] = useState("");
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const request = useRef<AbortController | null>(null);
  const credential = useRef<HTMLInputElement>(null);

  useEffect(() => () => request.current?.abort(), []);

  const { id, suffix, created_at } = item;
  const label = suffix ? `API key ending in ${suffix}` : "legacy API key";
  const visibilityLabel = `${token ? "Hide" : "Show"} ${label}`;

  async function act(action: "toggle" | "copy" | "delete") {
    if (request.current) return;
    setError("");
    setMessage("");
    if (action === "toggle" && token) {
      setToken("");
      return;
    }
    if (action === "delete" && !window.confirm(`Delete this ${label}? Navidrome clients using it will stop submitting listens.`)) return;

    const controller = new AbortController();
    const { signal } = controller;
    request.current = controller;
    setWorking(true);
    try {
      if (action === "delete") {
        await send<void>(`${keysPath}?id=${id}`, "DELETE", undefined, signal);
        if (!signal.aborted) onDeleted();
        return;
      }
      const value = token
        ? Promise.resolve(token)
        : get<ListenBrainzToken>(`${keysPath}/secret`, { id }, signal).then(result => result.token);
      if (action === "toggle") {
        const secret = await value;
        if (!signal.aborted) setToken(secret);
      } else {
        try {
          await copyKey(value);
          if (!signal.aborted) setMessage("API key copied.");
        } catch {
          await value;
          if (signal.aborted) return;
          if (token) credential.current?.select();
          setMessage(token ? "API key selected. Copy it with your keyboard." : "Clipboard unavailable. Show the key to copy it manually.");
        }
      }
    } catch (error) {
      if (!signal.aborted) setError((error as Error).message);
    } finally {
      if (!signal.aborted) setWorking(false);
      request.current = null;
    }
  }

  return <li className="api-key-item">
    <div className="api-key-row">
      <input ref={credential} aria-label={label} type="text" readOnly autoComplete="off" spellCheck={false}
        value={token || (suffix ? `••••••••••••${suffix}` : "Legacy API key")}
        onFocus={event => { if (token) event.currentTarget.select(); }} />
      <div className="api-key-actions">
        {suffix && <>
          <button type="button" className="icon-button" disabled={working} title={visibilityLabel} aria-label={visibilityLabel}
            onClick={() => void act("toggle")}><Icon name={token ? "eyeOff" : "eye"} /></button>
          <button type="button" className="icon-button" disabled={working} title={`Copy ${label}`} aria-label={`Copy ${label}`}
            onClick={() => void act("copy")}><Icon name="copy" /></button>
        </>}
        <button type="button" className="icon-button api-key-delete" disabled={working} title={`Delete ${label}`} aria-label={`Delete ${label}`}
          onClick={() => void act("delete")}><Icon name="trash" /></button>
      </div>
    </div>
    {created_at && <small>Created <time dateTime={created_at}>{new Date(created_at).toLocaleString()}</time></small>}
    {!suffix && <small>Generate a new key if you need to show or copy its value.</small>}
    {message && <small role="status">{message}</small>}
    {error && <p className="settings-error" role="alert">{error}</p>}
  </li>;
}

async function copyKey(value: Promise<string>) {
  const clipboard = navigator.clipboard;
  if (clipboard?.write && typeof ClipboardItem !== "undefined") {
    // Start the clipboard write during the click, even when the value needs a request.
    const text = value.then(secret => new Blob([secret], { type: "text/plain" }));
    void text.catch(() => {});
    await clipboard.write([new ClipboardItem({ "text/plain": text })]);
  } else {
    await clipboard.writeText(await value);
  }
}
