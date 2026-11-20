import { useEffect, useRef, useState } from "react";
import { get, send } from "../api/client";
import type { ListenBrainzToken, ListenBrainzTokenStatus } from "../api/client";

const tokenPath = "listenbrainz/token";

export function NavidromeSettings({ receiverURL }: { receiverURL: string }) {
  const [active, setActive] = useState<boolean>();
  const [token, setToken] = useState("");
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");
  const [attempt, setAttempt] = useState(0);
  const mutation = useRef<AbortController | null>(null);
  const credential = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    get<ListenBrainzTokenStatus>(tokenPath, {}, controller.signal).then(({ active }) => {
      if (!controller.signal.aborted) setActive(active);
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setError(error.message);
    });
    return () => {
      controller.abort();
      mutation.current?.abort();
    };
  }, [attempt]);

  async function change(action: "generate" | "revoke") {
    if (mutation.current) return;
    const controller = new AbortController();
    mutation.current = controller;
    setWorking(true);
    setError("");
    setMessage("");
    try {
      if (action === "generate") {
        const result = await send<ListenBrainzToken>(tokenPath, "POST", undefined, controller.signal);
        if (controller.signal.aborted) return;
        setToken(result.token);
      } else {
        await send<void>(tokenPath, "DELETE", undefined, controller.signal);
        if (controller.signal.aborted) return;
        setToken("");
        setMessage("API key revoked.");
      }
      setActive(action === "generate");
    } catch (error) {
      if (!controller.signal.aborted) setError((error as Error).message);
    } finally {
      if (!controller.signal.aborted) setWorking(false);
      mutation.current = null;
    }
  }

  async function copyToken() {
    setMessage("");
    try {
      await navigator.clipboard.writeText(token);
      setMessage("API key copied.");
    } catch {
      credential.current?.select();
      setMessage("API key selected. Copy it with your keyboard.");
    }
  }

  return <section className="settings-panel" aria-labelledby="navidrome-heading">
    <h2 id="navidrome-heading">Navidrome</h2>
    <p>Set <code>ND_LISTENBRAINZ_BASEURL</code> on your Navidrome server to the URL below and restart Navidrome.
      In your Navidrome user settings, enable <strong>Scrobble to ListenBrainz</strong> and paste your Viewer API key.</p>
    <div className="source-form">
      <label>ListenBrainz base URL
        <input id="navidrome-url" type="url" value={receiverURL} readOnly onFocus={event => event.currentTarget.select()} />
      </label>
      {active === undefined ? error
        ? <div><button type="button" className="settings-button" onClick={() => setAttempt(value => value + 1)}>Retry</button></div>
        : <p role="status">Checking your API key…</p> : <>
        <small>{active
          ? "Your account has an active API key. Generate a new key to replace it, then update Navidrome."
          : "Generate an API key for your account."}</small>
        <div id="navidrome-key" className="settings-actions">
          <button type="button" className="settings-button primary" disabled={working} onClick={() => void change("generate")}>
            {active ? "Generate new API key" : "Generate API key"}
          </button>
          {active && <button type="button" className="settings-button" disabled={working} onClick={() => void change("revoke")}>
            Revoke API key
          </button>}
        </div>
      </>}
      {token && <>
        <label>New API key
          <input ref={credential} type="text" value={token} readOnly autoComplete="off" spellCheck={false}
            onFocus={event => event.currentTarget.select()} />
          <small>Copy the key before leaving Preferences. Viewer shows it once.</small>
        </label>
        <div className="settings-actions">
          <button type="button" className="settings-button" disabled={working} onClick={() => void copyToken()}>Copy API key</button>
        </div>
      </>}
      {message && <p role="status">{message}</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
    </div>
  </section>;
}
