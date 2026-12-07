import { lazy, Suspense, useCallback, useEffect, useState } from "react";
import { get, APIError, setPlaySource, setSessionAccount } from "./api/client";
import type { Profile, Settings, HistoryStatus } from "./api/client";
import { SignIn } from "./components/Auth";
import { ErrorPage, isPageError, LoadFailure } from "./components/ErrorPage";
import { PublicProfilePage } from "./components/People";
import { StudioMode, useAppearance } from "./components/Preferences";
import type { AppearanceSettings } from "./components/Preferences";
import { Brand } from "./components/Shell";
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
  if (!profile) page = <SignedOut admin={isAdminPage} onSignedIn={(next) => {
    if (isAdminPage && next.is_admin) history.replaceState(null, "", "/");
    updateProfile(next);
  }} />;
  else if (isAdminPage) {
    if (!profile.is_admin) return <ErrorPage status={403} message="This area is restricted to the foss.fm administrator." />;
    page = <Suspense fallback={<SessionLoading />}>
      <Admin appearance={appearance} profile={profile} onSignOut={() => updateProfile(null)} />
    </Suspense>;
  } else {
    page = <SignedIn key={profile.username} appearance={appearance} profile={profile} onProfile={updateProfile} onSignOut={() => updateProfile(null)} />;
  }
  return <StudioMode value={appearance.value.interfaceStyle === "studio"}>{page}</StudioMode>;
}

function SignedOut({ admin, onSignedIn }: { admin: boolean; onSignedIn: (profile: Profile) => void }) {
  const [hash, setHash] = useState(location.hash);
  useEffect(() => {
    const change = () => setHash(location.hash);
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  const [page, query] = hash.slice(1).split("?", 2);
  const params = new URLSearchParams(query);
  const username = !admin && page === "people" ? params.get("username") : "";
  if (!username) return <SignIn admin={admin} onSignedIn={onSignedIn} />;
  return <main className="public-profile-page">
    <header className="public-profile-nav">
      <Brand href="/" />
      <a className="settings-button" href="/#login">Sign in</a>
    </header>
    <PublicProfilePage key={username} username={username} params={params} />
  </main>;
}

function SessionLoading() {
  return <main className="auth-page">
    <section className="auth-card">
      <Brand />
      <p role="status">Loading foss.fm…</p>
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
  const updateSettings = useCallback((next: Settings) => {
    setPlaySource(next.source_id);
    setSettings(next);
  }, []);
  const [error, setError] = useState<Error | null>(null);
  const [loadVersion, setLoadVersion] = useState(0);
  const [historyStatus, setHistoryStatus] = useState<HistoryStatus | null>(null);
  const [historyError, setHistoryError] = useState("");
  const [pollVersion, setPollVersion] = useState(0);
  const refresh = useCallback(() => setPollVersion((version) => version + 1), []);
  useEffect(() => {
    const controller = new AbortController();
    setError(null);
    get<Settings>("settings", {}, controller.signal)
      .then((current) => { if (!controller.signal.aborted) updateSettings(current); })
      .catch((err) => { if (!controller.signal.aborted) setError(err as Error); });
    return () => controller.abort();
  }, [loadVersion, updateSettings]);
  useEffect(() => {
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      const delay = 15_000 + Math.random() * 3000;
      try {
        if (document.visibilityState === "hidden") return;
        const status = await get<HistoryStatus>("history/status", {}, controller.signal);
        if (controller.signal.aborted) return;
        setHistoryStatus(prior => JSON.stringify(prior) === JSON.stringify(status) ? prior : status);
        setHistoryError("");
      } catch (err) {
        if (!controller.signal.aborted) setHistoryError((err as Error).message);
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
  }, [pollVersion, refresh]);

  if (!settings && error) return <LoadFailure error={error} onRetry={() => setLoadVersion((version) => version + 1)} />;
  if (!settings) return <SessionLoading />;
  return (
    <Dashboard key={settings.source_id} appearance={appearance} settings={settings} onSaved={updateSettings}
      historyStatus={historyStatus} historyError={historyError} refreshHistory={refresh}
      profile={profile} onProfile={onProfile} onSignOut={onSignOut} />
  );
}
