import { lazy, Suspense, useCallback, useEffect, useState } from "react";
import { get, APIError, setSessionAccount } from "./api/client";
import type { Profile, Settings, SyncStatus } from "./api/client";
import { AccountSettings, ListenerProfile } from "./components/Account";
import { SignIn } from "./components/Auth";
import { ErrorPage, isPageError, LoadFailure } from "./components/ErrorPage";
import { HistoryImportForm } from "./components/HistoryImport";
import { StudioMode, useAppearance } from "./components/Preferences";
import type { AppearanceSettings } from "./components/Preferences";
import { SourceForm } from "./components/SourceSettings";
import { Brand } from "./components/Shell";
import { SeasonalCorners } from "./components/SeasonalDecor";
import Dashboard from "./pages/Dashboard";

const Admin = lazy(() => import("./pages/Admin"));

export default function App() {
  const status = Number(document.querySelector('meta[name="viewer-page-status"]')?.getAttribute("content"));
  const isAdminPage = location.pathname === "/admin" || location.pathname === "/admin/";
  const missingPage = !isAdminPage && location.pathname !== "/";
  const [profile, setProfile] = useState<Profile | null | undefined>();
  const [error, setError] = useState<Error | null>(null);
  const [attempt, setAttempt] = useState(0);
  const updateProfile = useCallback((next: Profile | null) => {
    setSessionAccount(next?.username);
    setProfile(next);
  }, []);

  useEffect(() => {
    if (isPageError(status) || missingPage) return;
    const controller = new AbortController();
    setError(null);
    get<Profile>("auth/session", {}, controller.signal, false).then((current) => {
      if (!controller.signal.aborted) updateProfile(current);
    }).catch((err) => {
      if (controller.signal.aborted) return;
      if (err instanceof APIError && err.status === 401) updateProfile(null);
      else setError(err as Error);
    });
    return () => controller.abort();
  }, [attempt, missingPage, status, updateProfile]);

  const username = profile?.username;
  useEffect(() => {
    if (!username) return;
    const controller = new AbortController();
    function check() {
      if (document.visibilityState === "visible") {
        void get<Profile>("auth/session", {}, controller.signal).catch(() => {});
      }
    }
    const ended = (event: Event) => {
      if ((event as CustomEvent<string>).detail === username) updateProfile(null);
    };
    document.addEventListener("visibilitychange", check);
    window.addEventListener("pageshow", check);
    window.addEventListener("viewer-session-ended", ended);
    const timer = setInterval(check, 60_000);
    return () => {
      controller.abort();
      clearInterval(timer);
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("pageshow", check);
      window.removeEventListener("viewer-session-ended", ended);
    };
  }, [username, updateProfile]);

  const appearance = useAppearance(username);

  if (isPageError(status)) return <ErrorPage status={status} onRetry={status >= 500 ? () => location.reload() : undefined} />;
  if (missingPage) return <ErrorPage status={404} />;
  if (error) return <LoadFailure error={error} onRetry={() => setAttempt((value) => value + 1)} />;
  if (profile === undefined) return <SessionLoading />;
  let page;
  if (!profile) page = <SignIn admin={isAdminPage} onSignedIn={(next) => {
    if (next.is_admin && !isAdminPage) history.replaceState(null, "", "/admin");
    updateProfile(next);
  }} />;
  else if (isAdminPage) {
    if (!profile.is_admin) return <ErrorPage status={403} message="This area is restricted to the Viewer administrator." />;
    page = <Suspense fallback={<SessionLoading />}>
      <Admin appearance={appearance} profile={profile} onSignOut={() => updateProfile(null)} />
    </Suspense>;
  } else {
    page = <SignedIn key={profile.username} appearance={appearance} profile={profile} onProfile={updateProfile} onSignOut={() => updateProfile(null)} />;
  }
  return <StudioMode value={appearance.value.interfaceStyle === "studio"}>{page}</StudioMode>;
}

function SessionLoading() {
  return <main className="auth-page">
    <section className="auth-card">
      <Brand />
      <p role="status">Loading Viewer…</p>
    </section>
  </main>;
}

export type AccountProps = {
  profile: Profile;
  onProfile: (next: Profile) => void;
  onSignOut: () => void;
};

function SignedIn({ profile, onProfile, onSignOut, appearance }: AccountProps & { appearance: AppearanceSettings }) {
  const [settings, setSettings] = useState<Settings | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const [loadVersion, setLoadVersion] = useState(0);
  const [sync, setSync] = useState<SyncStatus | null>(null);
  const [syncError, setSyncError] = useState("");
  const [pollVersion, setPollVersion] = useState(0);
  const refresh = useCallback(() => setPollVersion((version) => version + 1), []);
  const sourceID = settings?.source_id;
  const [setupRoute, setSetupRoute] = useState(() => location.hash);
  const configured = settings?.configured;
  useEffect(() => {
    if (configured) return;
    const readHash = () => setSetupRoute(location.hash);
    readHash();
    window.addEventListener("hashchange", readHash);
    return () => window.removeEventListener("hashchange", readHash);
  }, [configured]);
  useEffect(() => {
    const controller = new AbortController();
    setError(null);
    get<Settings>("settings", {}, controller.signal)
      .then((current) => { if (!controller.signal.aborted) setSettings(current); })
      .catch((err) => { if (!controller.signal.aborted) setError(err as Error); });
    return () => controller.abort();
  }, [loadVersion]);
  useEffect(() => {
    if (!sourceID) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      let delay = 15_000 + Math.random() * 3000;
      try {
        if (document.visibilityState === "hidden") return;
        const status = await get<SyncStatus>("sync/status", {}, controller.signal);
        if (controller.signal.aborted) return;
        if (status.source_id !== sourceID) {
          setSettings(null);
          setSync(null);
          setLoadVersion((version) => version + 1);
          return;
        }
        setSync((prior) => JSON.stringify(prior) === JSON.stringify(status) ? prior : status);
        setSyncError("");
        if (status.state === "syncing") delay = 1000;
      } catch (err) {
        if (!controller.signal.aborted) setSyncError((err as Error).message);
      } finally {
        if (!controller.signal.aborted) timer = setTimeout(poll, delay);
      }
    }
    function onVisibility() {
      if (document.visibilityState === "visible") refresh();
    }
    document.addEventListener("visibilitychange", onVisibility);
    void poll();
    return () => {
      controller.abort();
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [sourceID, pollVersion, refresh]);

  function saved(next: Settings) {
    if (next.source_id !== sourceID) {
      location.hash = "overview";
      setSync(null);
      setSyncError("");
    }
    setSettings(next);
    refresh();
  }

  if (!settings && error) return <LoadFailure error={error} onRetry={() => setLoadVersion((version) => version + 1)} />;
  if (!settings || !settings.configured) {
    return (
      <main className="setup-page">
        <SeasonalCorners season={appearance.season} />
        <section className="setup-card">
          <Brand />
          {settings && (setupRoute === "#profile" || setupRoute === "#edit-profile") ?
            <><ListenerProfile profile={profile} editing={setupRoute === "#edit-profile"} onProfile={onProfile} season={appearance.season} />
              <a className="text-link" href="#overview">Back to setup</a></> : settings ? (
            <>
              <h1>Connect your listening source</h1>
              <HistoryImportForm settings={settings} onSaved={saved} account={profile.username} />
              <SourceForm settings={settings} onSaved={saved} />
              {profile.is_admin && <a className="settings-link" href="/admin">Administration</a>}
              <div className="setup-account"><AccountSettings profile={profile} onSignOut={onSignOut} /></div>
            </>
          ) : <p role="status">Loading Viewer settings…</p>}
        </section>
      </main>
    );
  }
  return (
    <Dashboard appearance={appearance} key={settings.source_id} settings={settings} onSaved={saved}
      sync={sync?.source_id === settings.source_id ? sync : null}
      syncError={syncError} refreshSync={refresh} profile={profile} onProfile={onProfile} onSignOut={onSignOut} />
  );
}
