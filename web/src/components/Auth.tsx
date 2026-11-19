import { useContext, useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { APIError, send } from "../api/client";
import type { Profile } from "../api/client";
import { Brand, Icon } from "./Shell";
import { StudioMode } from "./Preferences";
import "./Auth.css";

const minimumCharacters = 8;
const maximumBytes = 512;

function passwordRequirements(password: string) {
  // Match Go's Unicode character count and UTF-8 byte limit, including emoji.
  const characters = [...password].length;
  const tooLong = new TextEncoder().encode(password).length > maximumBytes;
  const remaining = Math.max(0, minimumCharacters - characters);
  return { characters, tooLong, remaining, valid: !tooLong && remaining === 0 };
}

function usernameRequirement(username: string) {
  const normalized = username.trim().toLowerCase();
  if (!normalized) return "Enter a username.";
  if (normalized.length < 3) return "Use at least 3 characters.";
  if (normalized.length > 32) return "Use no more than 32 characters.";
  if (!/^[a-z0-9]/.test(normalized)) return "Start with a letter or number.";
  if (!/^[a-z0-9_.-]+$/.test(normalized)) return "Use letters, numbers, dots, underscores or hyphens.";
  return "";
}

export function SignIn({ onSignedIn, admin = false }: { onSignedIn: (profile: Profile) => void; admin?: boolean }) {
  const studio = useContext(StudioMode);
  const [register, setRegister] = useState(() => location.hash === "#register");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPassword, setShowPassword] = useState(false);
  const [touched, setTouched] = useState({ username: false, password: false });
  const [error, setError] = useState("");
  const [taken, setTaken] = useState(false);
  const [working, setWorking] = useState(false);
  const usernameInput = useRef<HTMLInputElement>(null);
  const passwordInput = useRef<HTMLInputElement>(null);
  const request = useRef<AbortController | null>(null);
  const creating = register && !admin;
  const requirements = passwordRequirements(password);
  const usernameError = taken ? "That username is taken. Try another." : touched.username
    ? (creating ? usernameRequirement(username) : !username.trim() ? "Enter your username." : "") : "";
  const passwordError = touched.password && (!password || (creating && !requirements.valid));

  useEffect(() => {
    document.title = `${creating ? "Create account" : admin ? "Administrator sign in" : "Sign in"} — Viewer`;
  }, [creating, admin]);

  useEffect(() => {
    if (taken && !working) usernameInput.current?.focus();
  }, [taken, working]);

  useEffect(() => {
    function switchPage() {
      request.current?.abort();
      setWorking(false);
      setRegister(location.hash === "#register");
      setPassword("");
      setShowPassword(false);
      setTouched({ username: false, password: false });
      setTaken(false);
      setError("");
    }
    window.addEventListener("hashchange", switchPage);
    return () => {
      window.removeEventListener("hashchange", switchPage);
      request.current?.abort();
    };
  }, []);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (working) return;
    setTouched({ username: true, password: true });
    setError("");
    setTaken(false);
    if (creating ? usernameRequirement(username) : !username.trim()) {
      usernameInput.current?.focus();
      return;
    }
    if (!password || (creating && !requirements.valid)) {
      passwordInput.current?.focus();
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setWorking(true);
    try {
      const profile = await send<Profile>(creating ? "auth/register" : "auth/login", "POST", { username, password }, controller.signal);
      if (controller.signal.aborted) return;
      if (location.hash === "#register" || location.hash === "#login") {
        history.replaceState(null, "", "#overview");
      }
      onSignedIn(profile);
    } catch (err) {
      if (controller.signal.aborted) return;
      if (creating && err instanceof APIError && err.status === 409) {
        setTaken(true);
      } else setError((err as Error).message);
    } finally {
      if (!controller.signal.aborted) setWorking(false);
    }
  }

  return <div className="auth-screen">
    <header className="auth-header">
      <Brand href="/" />
    </header>
    <main className="auth-layout">
      <section className="auth-form-panel" aria-labelledby="auth-title">
        <div className="auth-intro">
          <h1 id="auth-title">{creating ? "Create your account" : admin ? "Administrator sign in" : "Sign in to Viewer"}</h1>
          <p>{creating ? "Set up a profile for your listening history." : admin ? "Manage your Viewer instance and its accounts." : "Open your listening history and stats."}</p>
        </div>
        <form className="auth-form" noValidate aria-busy={working} onSubmit={(event) => void submit(event)}>
          <div className="auth-field">
            <label htmlFor="auth-username">Username</label>
            <input id="auth-username" ref={usernameInput} name="username" value={username}
              onChange={(event) => { setUsername(event.target.value); setTaken(false); setError(""); }}
              onBlur={() => setTouched((value) => ({ ...value, username: true }))}
              autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={32}
              aria-invalid={Boolean(usernameError)} aria-describedby={creating || usernameError ? "auth-username-hint" : undefined}
              disabled={working} required />
            {(creating || usernameError) && <p id="auth-username-hint" className={usernameError ? "auth-field-error" : "auth-hint"}>
              {usernameError || "3–32 characters. Letters, numbers, dots, _ and -"}
            </p>}
          </div>
          <div className="auth-field">
            <label htmlFor="auth-password">Password</label>
            <div className="auth-password-input">
              <input id="auth-password" ref={passwordInput} name="password" type={showPassword ? "text" : "password"}
                value={password} onChange={(event) => { setPassword(event.target.value); setError(""); }}
                onBlur={() => setTouched((value) => ({ ...value, password: true }))}
                autoComplete={creating ? "new-password" : "current-password"} autoCapitalize="none" spellCheck={false}
                aria-invalid={Boolean(passwordError)} aria-describedby={creating ? "auth-password-status auth-password-hint" : passwordError ? "auth-password-error" : undefined}
                maxLength={512} disabled={working} required />
              <button type="button" className="auth-password-toggle" aria-controls="auth-password"
                aria-label={showPassword ? "Hide password" : "Show password"} aria-pressed={showPassword}
                disabled={working} onClick={() => setShowPassword((value) => !value)}>
                <svg width="19" height="19" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden="true">
                  <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z" /><circle cx="12" cy="12" r="3" />
                  {showPassword && <path d="m3 3 18 18" />}
                </svg>
              </button>
            </div>
            {creating ? <PasswordMeter password={password} /> : passwordError &&
              <p id="auth-password-error" className="auth-field-error">Enter your password.</p>}
          </div>
          {error && <p className="auth-error" role="alert">{error}</p>}
          <button className="auth-submit-button" type="submit" disabled={working}>
            {working && <span className="auth-spinner" aria-hidden="true" />}
            {working ? (creating ? "Creating account…" : "Signing in…") : (creating ? "Create account" : "Sign in")}
          </button>
        </form>
        <p className="auth-mode-switch">{admin ? <a href="/">Back to Viewer</a> : <>
          {creating ? "Already have an account?" : "New to Viewer?"}{" "}
          <a href={creating ? "#login" : "#register"}>{creating ? "Sign in" : "Create an account"}</a>
        </>}</p>
        <div className="auth-form-note">
          <svg width="17" height="17" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden="true">
            <rect x="5" y="10" width="14" height="11" rx="2" /><path d="M8 10V7a4 4 0 0 1 8 0v3" />
          </svg>
          <p>{admin ? "Use the administrator account configured on your server." : "Your account lives on this Viewer instance. Connect Navidrome in Preferences after signing in."}</p>
        </div>
      </section>
      {!studio && <ListeningPanel />}
    </main>
    <footer className="auth-footer"><span>Viewer</span><span>Self-hosted. Made for your music.</span></footer>
  </div>;
}

function PasswordMeter({ password }: { password: string }) {
  const { characters, tooLong, remaining, valid } = passwordRequirements(password);
  const status = tooLong ? "Password is too long" : valid ? "Length requirement met" : !characters
    ? `Use at least ${minimumCharacters} characters` : `${remaining} more ${remaining === 1 ? "character" : "characters"} needed`;
  const state = tooLong ? "too-long" : valid ? "ready" : !characters ? "empty" : characters < minimumCharacters / 2 ? "short" : "almost";
  return <div className="auth-password-meter" data-state={state}>
    <div className="auth-meter-label" id="auth-password-status" aria-live="polite" aria-atomic="true">
      <span>{valid && <span aria-hidden="true">✓ </span>}{status}</span>
      <span className="auth-character-count" aria-hidden="true">{valid ? `${characters} characters` : `${characters} / ${minimumCharacters}`}</span>
    </div>
    <div className="auth-meter-track" role="meter" aria-label="Password requirements" aria-valuemin={0}
      aria-valuemax={minimumCharacters} aria-valuenow={Math.min(characters, minimumCharacters)} aria-valuetext={status}>
      <span style={{ width: `${tooLong ? 100 : Math.min(characters / minimumCharacters * 100, 100)}%` }} />
    </div>
    <p id="auth-password-hint" className="auth-hint">{tooLong
      ? "Use a shorter password (maximum 512 bytes)."
      : "Try a few unrelated words. Spaces are welcome."}</p>
  </div>;
}

function ListeningPanel() {
  const [paused, setPaused] = useState(false);
  return <aside className="auth-listening-panel" aria-labelledby="auth-listening-title">
    <div className="auth-listening-copy">
      <h2 id="auth-listening-title">Every listen<br /> has a story.</h2>
      <p>Find the favourites, the phases, and the songs you always come back to.</p>
    </div>
    <div className="auth-record-scene" data-paused={paused}>
      <svg className="auth-record-art" viewBox="0 0 480 350" fill="none" aria-hidden="true">
        <g transform="rotate(-12 156 188)">
          <rect x="35" y="67" width="244" height="244" rx="18" fill="var(--record-paper, var(--surface-low))" />
          <path d="M35 231 253 104a17 17 0 0 1 26 15v174a18 18 0 0 1-18 18H53a18 18 0 0 1-18-18Z" fill="var(--record-print, var(--accent))" />
          <circle cx="121" cy="156" r="52" fill="var(--record-illustration, var(--accent-soft))" />
          <path d="M69 156a52 52 0 0 0 104 0Z" fill="var(--record-illustration-shadow, var(--surface-high))" />
          <path d="M57 88h59M57 95h36" stroke="var(--record-sleeve-lines, var(--accent))" strokeLinecap="round" strokeWidth="3" />
          <path d="M185 284h71" stroke="var(--record-sleeve-credit, var(--accent-ink))" strokeLinecap="round" strokeWidth="3" />
        </g>
        <circle cx="288" cy="188" r="132" fill="#000" opacity=".07" transform="translate(2 6)" />
        <g className="auth-vinyl-disc">
          <circle cx="288" cy="184" r="132" fill="#252526" />
          {[122, 116, 110, 104, 98, 92, 86, 80, 74, 68, 62, 56].map((r) =>
            <circle key={r} cx="288" cy="184" r={r} stroke="#414143" strokeWidth=".7" />)}
          <path d="M212 82a127 127 0 0 1 147-4l-49 71-21 7-24-3Z" fill="#fff" opacity=".055" />
          <path d="M218 287a127 127 0 0 0 143 3l-52-74-22-6-20 6Z" fill="#fff" opacity=".055" />
          <circle cx="288" cy="184" r="45" fill="var(--record-label, var(--accent))" />
          <circle cx="288" cy="184" r="38" stroke="var(--record-label-ink, var(--accent-ink))" strokeOpacity=".4" strokeWidth=".7" />
          <text x="288" y="173" fill="var(--record-label-ink, var(--accent-ink))" textAnchor="middle" fontSize="11" fontWeight="700">Viewer</text>
          <circle cx="288" cy="184" r="4" fill="#e9e7e0" />
        </g>
        <circle cx="431" cy="52" r="15" fill="#d0d1ce" />
        <circle cx="431" cy="52" r="7" fill="#777d7d" />
        <path d="M431 52v101l-40 60" stroke="#000" strokeOpacity=".1" strokeWidth="8" strokeLinecap="round" transform="translate(2 3)" />
        <path d="M431 52v101l-40 60" stroke="#a3abaa" strokeWidth="6" strokeLinecap="round" />
        <path d="m395 205-13 20" stroke="#3b4444" strokeWidth="12" />
      </svg>
      <button className="auth-motion-toggle" type="button" aria-label={paused ? "Play record animation" : "Pause record animation"}
        onClick={() => setPaused((value) => !value)}>
        <span aria-hidden="true">{paused ? "▷" : "Ⅱ"}</span> {paused ? "Play animation" : "Pause animation"}
      </button>
    </div>
    <div className="auth-features">
      <div><Icon name="history" /><div><h3>Rediscover your rotation</h3><p>Your albums, artists and listening history, together.</p></div></div>
      <div><Icon name="calendar" /><div><h3>See your listening take shape</h3><p>Explore the patterns across your days and years.</p></div></div>
    </div>
  </aside>;
}
