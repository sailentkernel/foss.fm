import { PageHeading, Shell } from "../components/Shell";
import type { AppearanceSettings } from "../components/Preferences";
import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { get, send } from "../api/client";
import type { Profile } from "../api/client";
import type { components } from "../api/schema";
import { DeleteAccountDialog } from "../components/DeleteAccountDialog";

type Account = components["schemas"]["AdminAccount"];
type Log = components["schemas"]["AdminLog"];
type ServerSettings = components["schemas"]["ServerSettings"];
type ArtworkBackfill = components["schemas"]["ArtworkBackfill"];
type Page<T> = { items: T[]; next_cursor: string | null };

const sections = { accounts: "Accounts", logs: "Activity log", server: "Server settings" } as const;
type Section = keyof typeof sections;

function currentSection(): Section {
  const name = location.hash.slice(1);
  return Object.hasOwn(sections, name) ? name as Section : "accounts";
}

export default function Admin({ profile, onSignOut, appearance }: { profile: Profile; onSignOut: () => void; appearance: AppearanceSettings }) {
  const [section, setSection] = useState(currentSection);
  const [signingOut, setSigningOut] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const previous = document.title;
    document.title = "Administration · foss.fm";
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
    <Shell home="/" navLabel="Administration navigation" skipLabel="Skip to administration" pageClass="admin-page"
      layout={appearance.value.layout} navigationColors={appearance.navigationColors} season={appearance.season}
      links={(Object.keys(sections) as Section[]).map((key) => ({
        label: sections[key], href: "#" + key, active: key === section,
        icon: key === "accounts" ? "artists" : key === "logs" ? "history" : "settings",
      }))}
      footer={<button className="nav-link" disabled={signingOut} onClick={() => void signOut()}>Sign out</button>}>
      <PageHeading title="Administration" subtitle={`Signed in as ${profile.username}`}>
        <a className="settings-button" href="/">Open foss.fm</a>
      </PageHeading>
      {error && <p className="settings-error notice" role="alert">{error}</p>}
      {section === "accounts" && <Accounts />}
      {section === "logs" && <Logs />}
      {section === "server" && <Settings />}
    </Shell>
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
  const [deleteTarget, setDeleteTarget] = useState<Account | null>(null);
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
          <p>Manage who can sign in to this foss.fm instance.</p>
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
                      {account.is_admin ? <span className="admin-managed">Environment</span> : <div className="admin-account-actions">
                        <button className="settings-button" aria-label={`${account.banned ? "Unban" : "Ban"} ${account.username}`}
                          onClick={() => { setMessage(""); setTarget(account); }}>{account.banned ? "Unban" : "Ban"}</button>
                        <button className="settings-button danger" aria-label={`Delete ${account.username}`}
                          onClick={() => { setMessage(""); setDeleteTarget(account); }}>Delete</button>
                      </div>}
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
      {deleteTarget && <DeleteAccountDialog username={deleteTarget.username} onClose={() => setDeleteTarget(null)} onDeleted={() => {
        setMessage(`${deleteTarget.username} was deleted.`);
        setDeleteTarget(null);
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
        "This member will be signed out. foss.fm will stop starting background jobs for their account until you unban them."}</p>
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
  account_deleted: "Account deleted",
  server_settings_changed: "Server settings changed",
  server_started: "foss.fm started",
  server_stopped: "foss.fm stopped",
  background_error: "Background job failed",
  server_error: "Server error",
  sign_in: "Sign-in",
  sign_out: "Sign-out",
  registration: "Registration",
  access_denied: "Access denied",
  not_found: "Page or resource missing",
  source_settings_saved: "History settings saved",
  history_settings_saved: "History settings saved",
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
    settings?.background_paused !== draft?.background_paused || settings?.online_artwork !== draft?.online_artwork ||
    settings?.ldap_access_checks !== draft?.ldap_access_checks;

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
          <p>These settings apply to the whole foss.fm instance.</p>
        </div>
      </div>
      {draft ? (
        <form onSubmit={(event) => void save(event)}>
          <div className="admin-switches">
            <label>
              <span><strong>Allow new registrations</strong><small>Let visitors create a foss.fm account from the sign-in page.</small></span>
              <input type="checkbox" checked={draft.registration_open} disabled={working} onChange={(event) => {
                setDraft({ ...draft, registration_open: event.target.checked });
                setMessage("");
              }} />
            </label>
            <label>
              <span><strong>LDAP access checks</strong><small>Check directory eligibility before accepting existing sessions and ListenBrainz keys.</small></span>
              <input type="checkbox" checked={draft.ldap_access_checks} disabled={working} onChange={(event) => {
                setDraft({ ...draft, ldap_access_checks: event.target.checked });
                setMessage("");
              }} />
            </label>
            <label>
              <span><strong>Online artwork</strong><small>Look up missing album covers and artist photos for this foss.fm instance.</small></span>
              <input type="checkbox" checked={draft.online_artwork} disabled={working} onChange={(event) => {
                setDraft({ ...draft, online_artwork: event.target.checked });
                setMessage("");
              }} />
            </label>
            <label>
              <span><strong>Pause background processing</strong><small>Hold new artwork jobs. Jobs already running can finish.</small></span>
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
      {settings && <ArtworkBackfillControl enabled={settings.online_artwork} paused={settings.background_paused} />}
    </section>
  );
}


function ArtworkBackfillControl({ enabled, paused }: { enabled: boolean; paused: boolean }) {
  const [status, setStatus] = useState<ArtworkBackfill>();
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!enabled || working) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function update() {
      try {
        const progress = await get<ArtworkBackfill>("admin/artwork", {}, controller.signal);
        if (controller.signal.aborted) return;
        setStatus(progress);
        const slow = paused || progress.paused || progress.failed_libraries ||
          !progress.pending && !progress.libraries_to_scan;
        timer = setTimeout(update, slow ? 15000 : 4000);
      } catch {
        if (!controller.signal.aborted) timer = setTimeout(update, 15000);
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
    setError("");
    try {
      setStatus(await send<ArtworkBackfill>("admin/artwork", method, method === "POST" ? {} : undefined));
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setWorking(false);
    }
  }

  const scanning = status?.libraries_to_scan ?? 0;
  const pending = status?.pending ?? 0;
  const retrying = status?.retrying ?? 0;
  const active = scanning > 0 || pending > 0 || retrying > 0;
  const total = status?.total ?? 0;
  const completed = (status?.ready ?? 0) + (status?.missing ?? 0) + (status?.skipped ?? 0);
  const issue = status?.issue === "storage_limit"
    ? "Artwork storage has reached its limit. Check the data volume’s free space."
    : status?.issue === "store_busy" ? "The artwork database is busy. The worker will retry."
    : status?.failed_libraries ? "The worker could not access artwork storage. Check the server logs for details." : "";
  const waiting = status?.provider_issue ? `Waiting for an artwork provider (${status.provider_issue}). Lookups that need it will retry automatically.`
    : retrying ? "Some lookups are waiting for provider retries." : "";
  const progress = !enabled ? "Save Online artwork as enabled to start a scan."
    : status?.paused ? "Artwork fetching stopped. Resume to continue the existing queue."
    : paused && active ? "Paused. Artwork work will resume when background processing is enabled."
    : scanning ? `${scanning} ${scanning === 1 ? "library" : "libraries"} waiting or being scanned.`
    : pending ? "Fetching artwork…"
    : waiting || (status?.scan_id && !issue ? (total ? "Scan complete." : "Scan complete. There was no missing artwork to queue.") : "");
  const showWaiting = Boolean(enabled && !paused && !status?.paused && (pending || scanning) && waiting);

  return <section aria-labelledby="admin-artwork">
    <div className="admin-section-heading">
      <div>
        <h3 id="admin-artwork">Library artwork</h3>
        <p>Queue missing album covers and artist photos for all active accounts. Local uploads and existing artwork are kept.</p>
      </div>
      <div className="settings-actions">
        <button className="settings-button" disabled={!enabled || working || !status?.paused && active && !issue}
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
    {(progress || issue || error) && <div className="admin-feedback">
      {progress && <p role="status">{progress}</p>}
      {showWaiting && <p>{waiting}</p>}
      {issue && <p className="settings-error" role="alert">{issue}</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
    </div>}
  </section>;
}
