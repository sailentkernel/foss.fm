import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { get, send } from "../api/client";
import type { Profile } from "../api/client";
import type { components } from "../api/schema";

type Account = components["schemas"]["AdminAccount"];
type Log = components["schemas"]["AdminLog"];
type ServerSettings = components["schemas"]["ServerSettings"];
type Page<T> = { items: T[]; next_cursor: string | null };

const sections = { accounts: "Accounts", logs: "Activity log", server: "Server settings" } as const;
type Section = keyof typeof sections;

function currentSection(): Section {
  const name = location.hash.slice(1);
  return Object.hasOwn(sections, name) ? name as Section : "accounts";
}

export default function Admin({ profile, onSignOut }: { profile: Profile; onSignOut: () => void }) {
  const [section, setSection] = useState(currentSection);
  const [signingOut, setSigningOut] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const previous = document.title;
    document.title = "Administration · Maloja Viewer";
    const change = () => {
      if (location.hash !== "#main") setSection(currentSection());
    };
    window.addEventListener("hashchange", change);
    return () => {
      document.title = previous;
      window.removeEventListener("hashchange", change);
    };
  }, []);

  async function signOut() {
    setSigningOut(true);
    setError("");
    try {
      await send("auth/logout", "POST", {});
      onSignOut();
    } catch (err) {
      setError((err as Error).message);
      setSigningOut(false);
    }
  }

  return (
    <>
      <a className="skip" href="#main">Skip to administration</a>
      <header className="app-header admin-header">
        <a className="brand" href="/" aria-label="Maloja Viewer home"><span>maloja<b>.</b></span></a>
        <nav aria-label="Administration navigation">
          {(Object.keys(sections) as Section[]).map((key) => (
            <a key={key} href={"#" + key} aria-current={key === section ? "page" : undefined}>{sections[key]}</a>
          ))}
        </nav>
        <button className="settings-button admin-signout" disabled={signingOut} onClick={() => void signOut()}>Sign out</button>
      </header>
      <main id="main" tabIndex={-1} className="page settings-page admin-page">
        <div className="page-heading admin-heading">
          <div>
            <h1>Administration</h1>
            <p>Signed in as {profile.username}</p>
          </div>
          <a className="settings-button" href="/">Open Viewer <span aria-hidden="true">↗</span></a>
        </div>
        {error && <p className="settings-error notice" role="alert">{error}</p>}
        {section === "accounts" && <Accounts />}
        {section === "logs" && <Logs />}
        {section === "server" && <Settings />}
      </main>
      <footer className="app-footer"><span>Maloja Viewer · Administration</span></footer>
    </>
  );
}

function usePage<T>(path: string, cursorKey: string, prefix = "") {
  const [cursors, setCursors] = useState<string[]>([]);
  const [data, setData] = useState<Page<T> | null>(null);
  const [error, setError] = useState("");
  const [reload, setReload] = useState(0);
  const cursor = cursors.at(-1);

  useEffect(() => {
    const controller = new AbortController();
    setData(null);
    setError("");
    const query: Record<string, string> = {};
    if (cursor) query[cursorKey] = cursor;
    if (prefix) query.prefix = prefix;
    void get<Page<T>>(path, query, controller.signal).then((page) => {
      if (!controller.signal.aborted) setData(page);
    }).catch((err: Error) => {
      if (!controller.signal.aborted) setError(err.message);
    });
    return () => controller.abort();
  }, [path, cursorKey, cursor, prefix, reload]);

  return {
    data,
    error,
    pageNumber: cursors.length + 1,
    previous: () => setCursors((values) => values.slice(0, -1)),
    next: () => {
      const next = data?.next_cursor;
      if (next) setCursors((values) => [...values, next]);
    },
    refresh: () => setReload((value) => value + 1),
    first: () => {
      setCursors([]);
      setReload((value) => value + 1);
    },
  };
}

function Pagination({ pageNumber, previous, next, hasNext }: {
  pageNumber: number;
  previous: () => void;
  next: () => void;
  hasNext: boolean;
}) {
  if (!hasNext && pageNumber === 1) return null;
  return (
    <nav className="admin-pagination" aria-label="Pagination">
      <button className="settings-button" disabled={pageNumber === 1} onClick={previous}>Previous</button>
      <span>Page {pageNumber}</span>
      <button className="settings-button" disabled={!hasNext} onClick={next}>Next</button>
    </nav>
  );
}

function LoadError({ message, retry }: { message: string; retry: () => void }) {
  return <div className="admin-feedback">
    <p className="settings-error" role="alert">{message}</p>
    <button className="settings-button" onClick={retry}>Try again</button>
  </div>;
}

function Accounts() {
  const [search, setSearch] = useState("");
  const [prefix, setPrefix] = useState("");
  const [target, setTarget] = useState<Account | null>(null);
  const [message, setMessage] = useState("");
  const page = usePage<Account>("admin/accounts", "after", prefix);

  function searchAccounts(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPrefix(search.trim());
    page.first();
  }

  return (
    <section aria-labelledby="admin-accounts">
      <div className="admin-section-heading">
        <div>
          <h2 id="admin-accounts">Accounts</h2>
          <p>Manage who can sign in to this Viewer instance.</p>
        </div>
        <form className="admin-search" onSubmit={searchAccounts}>
          <label className="sr-only" htmlFor="account-search">Username starts with</label>
          <input id="account-search" type="search" placeholder="Username starts with…" maxLength={32}
            value={search} onChange={(event) => setSearch(event.target.value)} />
          <button className="settings-button">Search</button>
        </form>
      </div>
      {message && <p className="notice" role="status">{message}</p>}
      {page.error ? <LoadError message={page.error} retry={page.refresh} /> : !page.data ? (
        <p className="notice" role="status">Loading accounts…</p>
      ) : (
        <>
          <div className="admin-table-wrap">
            <table className="admin-table accounts-table">
              <thead><tr><th scope="col">Username</th><th scope="col">Role</th><th scope="col">Status</th><th scope="col"><span className="sr-only">Action</span></th></tr></thead>
              <tbody>
                {page.data.items.map((account) => (
                  <tr key={account.username}>
                    <th scope="row"><span className="admin-avatar" aria-hidden="true">{account.username[0].toUpperCase()}</span>{account.username}</th>
                    <td>{account.is_admin ? "Administrator" : "Member"}</td>
                    <td><span className={`admin-status${account.banned ? " attention" : ""}`}>
                      {account.banned ? (account.is_admin ? "Disabled" : "Banned") : "Active"}
                    </span></td>
                    <td className="admin-action">
                      {account.is_admin ? <span className="admin-managed">Environment</span> :
                        <button className="settings-button" aria-label={`${account.banned ? "Unban" : "Ban"} ${account.username}`}
                          onClick={() => { setMessage(""); setTarget(account); }}>{account.banned ? "Unban" : "Ban"}</button>}
                    </td>
                  </tr>
                ))}
                {page.data.items.length === 0 && <tr><td colSpan={4} className="admin-empty">No accounts found.</td></tr>}
              </tbody>
            </table>
          </div>
          <Pagination {...page} hasNext={!!page.data.next_cursor} />
        </>
      )}
      {target && <BanDialog account={target} onClose={() => setTarget(null)} onSaved={(account) => {
        setTarget(null);
        setMessage(account.banned ? `${account.username} was banned and signed out.` : `${account.username} can sign in again.`);
        page.refresh();
      }} />}
    </section>
  );
}

function BanDialog({ account, onClose, onSaved }: {
  account: Account;
  onClose: () => void;
  onSaved: (account: Account) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const action = account.banned ? "Unban" : "Ban";

  useEffect(() => {
    const element = dialog.current;
    element?.showModal();
    return () => element?.close();
  }, []);

  async function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setWorking(true);
    setError("");
    try {
      const saved = await send<Account>("admin/accounts", "PUT", { username: account.username, banned: !account.banned });
      onSaved(saved);
    } catch (err) {
      setError((err as Error).message);
      setWorking(false);
    }
  }

  return (
    <dialog ref={dialog} className="admin-dialog" aria-labelledby="ban-title" aria-describedby="ban-description"
      onCancel={(event) => { event.preventDefault(); if (!working) onClose(); }}>
      <h2 id="ban-title">{action} {account.username}?</h2>
      <p id="ban-description">{account.banned ? "This member will be able to sign in again." :
        "This member will be signed out. Viewer will stop starting background jobs for their account until you unban them."}</p>
      <form className="settings-actions" onSubmit={(event) => void confirm(event)}>
        <button type="button" className="settings-button" onClick={onClose} disabled={working}>Cancel</button>
        <button className="settings-button primary" disabled={working}>{working ? "Saving…" : action + " account"}</button>
      </form>
      {error && <p className="settings-error" role="alert">{error}</p>}
    </dialog>
  );
}

const logLabels: Record<string, string> = {
  account_banned: "Account banned",
  account_unbanned: "Account unbanned",
  server_settings_changed: "Server settings changed",
  server_started: "Viewer started",
  server_stopped: "Viewer stopped",
  background_error: "Background job failed",
  server_error: "Server error",
  sign_in: "Sign-in",
  sign_out: "Sign-out",
  registration: "Registration",
  access_denied: "Access denied",
  not_found: "Page or resource missing",
  source_settings_saved: "Source settings saved",
  sync_queued: "Sync queued",
};

function Logs() {
  const page = usePage<Log>("admin/logs", "before");

  return (
    <section aria-labelledby="admin-logs">
      <div className="admin-section-heading">
        <div>
          <h2 id="admin-logs">Activity log</h2>
          <p>Recent sign-ins, administrative changes, and server errors. Times are shown in UTC.</p>
        </div>
        <button className="settings-button" onClick={page.first}>Refresh log</button>
      </div>
      {page.error ? <LoadError message={page.error} retry={page.refresh} /> : !page.data ? (
        <p className="notice" role="status">Loading activity…</p>
      ) : (
        <>
          <div className="admin-table-wrap">
            <table className="admin-table logs-table" role="table">
              <thead role="rowgroup"><tr role="row"><th scope="col" role="columnheader">Time (UTC)</th><th scope="col" role="columnheader">Event</th><th scope="col" role="columnheader">Account</th><th scope="col" role="columnheader">Details</th></tr></thead>
              <tbody role="rowgroup">
                {page.data.items.map((entry) => (
                  <tr key={entry.id} role="row">
                    <td role="cell"><time dateTime={entry.created_at}>{entry.created_at.replace("T", " ").replace(/Z$/, "")}</time></td>
                    <th scope="row" role="rowheader">{logLabels[entry.event] ?? entry.event}</th>
                    <td className="log-actor" role="cell">{entry.actor || "—"}</td>
                    <td className="log-detail" role="cell">
                      {entry.status && <span className={`admin-status${entry.status >= 400 ? " attention" : ""}`}>{entry.status}</span>}
                      {entry.detail || (!entry.status && "—")}
                    </td>
                  </tr>
                ))}
                {page.data.items.length === 0 && <tr role="row"><td role="cell" colSpan={4} className="admin-empty">No activity has been recorded.</td></tr>}
              </tbody>
            </table>
          </div>
          <Pagination {...page} hasNext={!!page.data.next_cursor} />
        </>
      )}
    </section>
  );
}

function Settings() {
  const [settings, setSettings] = useState<ServerSettings | null>(null);
  const [draft, setDraft] = useState<ServerSettings | null>(null);
  const [working, setWorking] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    void get<ServerSettings>("admin/settings", {}, controller.signal).then((value) => {
      if (controller.signal.aborted) return;
      setSettings(value);
      setDraft(value);
    }).catch((err: Error) => {
      if (!controller.signal.aborted) setError(err.message);
    });
    return () => controller.abort();
  }, [attempt]);

  const changed = settings?.registration_open !== draft?.registration_open ||
    settings?.background_paused !== draft?.background_paused;

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!draft) return;
    setWorking(true);
    setError("");
    setMessage("");
    try {
      const saved = await send<ServerSettings>("admin/settings", "PUT", draft);
      setSettings(saved);
      setDraft(saved);
      setMessage("Server settings saved.");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setWorking(false);
    }
  }

  return (
    <section aria-labelledby="admin-server">
      <div className="admin-section-heading">
        <div>
          <h2 id="admin-server">Server settings</h2>
          <p>These settings apply to the whole Viewer instance.</p>
        </div>
      </div>
      {draft ? (
        <form onSubmit={(event) => void save(event)}>
          <div className="admin-switches">
            <label>
              <span><strong>Allow new registrations</strong><small>Let visitors create a Viewer account from the sign-in page.</small></span>
              <input type="checkbox" checked={draft.registration_open} disabled={working} onChange={(event) => {
                setDraft({ ...draft, registration_open: event.target.checked });
                setMessage("");
              }} />
            </label>
            <label>
              <span><strong>Pause background processing</strong><small>Hold new sync and artwork jobs. Jobs already running can finish.</small></span>
              <input type="checkbox" checked={draft.background_paused} disabled={working} onChange={(event) => {
                setDraft({ ...draft, background_paused: event.target.checked });
                setMessage("");
              }} />
            </label>
          </div>
          <div className="admin-feedback">
            <button className="settings-button primary" disabled={working || !changed}>{working ? "Saving…" : "Save settings"}</button>
            {message && <p role="status">{message}</p>}
            {error && <p className="settings-error" role="alert">{error}</p>}
          </div>
        </form>
      ) : error ? <LoadError message={error} retry={() => setAttempt((value) => value + 1)} /> :
        <p className="notice" role="status">Loading server settings…</p>}
    </section>
  );
}
