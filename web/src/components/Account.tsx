import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { avatarImage, send } from "../api/client";
import type { Profile } from "../api/client";

export function SignIn({ onSignedIn, admin = false }: { onSignedIn: (profile: Profile) => void; admin?: boolean }) {
  const [register, setRegister] = useState(() => location.hash === "#register");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [working, setWorking] = useState(false);
  const creating = register && !admin;

  useEffect(() => {
    function switchPage() {
      setRegister(location.hash === "#register");
      setPassword("");
      setError("");
    }
    window.addEventListener("hashchange", switchPage);
    return () => window.removeEventListener("hashchange", switchPage);
  }, []);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setError("");
    setWorking(true);
    try {
      const profile = await send<Profile>(creating ? "auth/register" : "auth/login", "POST", { username, password });
      if (location.hash === "#register" || location.hash === "#login") {
        history.replaceState(null, "", "#overview");
      }
      onSignedIn(profile);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setWorking(false);
    }
  }

  return (
    <main className="auth-page">
      <section className="auth-card" aria-labelledby="auth-title">
        <div className="brand" aria-label="Maloja Viewer"><span>maloja<b>.</b></span></div>
        <h1 id="auth-title">{creating ? "Create your account" : "Sign in to Viewer"}</h1>
        <form className="source-form" onSubmit={(event) => void submit(event)}>
          <label>
            Username
            <input value={username} onChange={(event) => setUsername(event.target.value)}
              autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={32}
              disabled={working} required />
            {creating && <small>3–32 characters. Start with a letter or number. Dots, underscores, and hyphens are allowed.</small>}
          </label>
          <label>
            Password
            <input type="password" value={password} onChange={(event) => setPassword(event.target.value)}
              autoComplete={creating ? "new-password" : "current-password"} minLength={creating ? 15 : undefined}
              maxLength={512} disabled={working} required />
            {creating && <small>Use at least 15 characters.</small>}
          </label>
          {error && <p className="settings-error" role="alert">{error}</p>}
          <button className="settings-button primary auth-submit" disabled={working}>
            {working ? (creating ? "Creating account…" : "Signing in…") : (creating ? "Create account" : "Sign in")}
          </button>
        </form>
        <p className="auth-switch">
          {admin ? <a href="/">Back to Viewer</a> : <>
            {creating ? "Already have an account?" : "New to Viewer?"}{" "}
            <a href={creating ? "#login" : "#register"}>{creating ? "Sign in" : "Create an account"}</a>
          </>}
        </p>
      </section>
    </main>
  );
}

export function AccountSettings({
  profile,
  onProfile,
  onSignOut,
}: {
  profile: Profile;
  onProfile: (profile: Profile) => void;
  onSignOut: () => void;
}) {
  const [picture, setPicture] = useState("");
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    let url = "";
    setPicture("");
    if (profile.has_avatar) {
      void avatarImage(controller.signal).then((blob) => {
        if (!controller.signal.aborted) {
          url = URL.createObjectURL(blob);
          setPicture(url);
        }
      }).catch((err: Error) => {
        if (!controller.signal.aborted) setError(err.message);
      });
    }
    return () => {
      controller.abort();
      if (url) URL.revokeObjectURL(url);
    };
  }, [profile.avatar_version, profile.has_avatar]);

  async function update(file?: File) {
    setWorking(true);
    setError("");
    setMessage("");
    try {
      if (file && file.size > 2 * 1024 * 1024) throw new Error("Choose a JPEG or PNG up to 2 MiB.");
      const image = file ? await readBase64(file) : "";
      const saved = await send<Profile>("auth/avatar", "PUT", { image_base64: image });
      onProfile(saved);
      setMessage(file ? "Profile picture saved." : "Profile picture removed.");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setWorking(false);
    }
  }

  async function signOut() {
    setWorking(true);
    setError("");
    setMessage("");
    try {
      await send("auth/logout", "POST", {});
      onSignOut();
    } catch (err) {
      setError((err as Error).message);
      setWorking(false);
    }
  }

  return (
    <section className="settings-panel account-settings">
      <h2>Account</h2>
      <div className="account-details">
        {picture ? <img className="profile-picture" src={picture} alt="Your profile picture" /> :
          <span className="profile-picture" aria-hidden="true">{profile.username.charAt(0).toUpperCase()}</span>}
        <div><strong>{profile.username}</strong><p>Private profile</p></div>
      </div>
      <form className="source-form" onSubmit={(event) => {
        event.preventDefault();
        const form = event.currentTarget;
        const input = form.elements.namedItem("avatar") as HTMLInputElement;
        const file = input.files?.[0];
        if (file) {
          input.value = "";
          void update(file);
        } else {
          setError("Choose a profile picture first.");
        }
      }}>
        <label>
          Profile picture
          <input name="avatar" type="file" accept="image/jpeg,image/png" disabled={working} />
          <small>JPEG or PNG, up to 2 MiB and 4 megapixels.</small>
        </label>
        <div className="settings-actions">
          <button className="settings-button primary" disabled={working}>Upload picture</button>
          {profile.has_avatar && (
            <button className="settings-button" type="button" disabled={working} onClick={() => void update()}>Remove picture</button>
          )}
          <button className="settings-button" type="button" disabled={working} onClick={() => void signOut()}>Sign out</button>
        </div>
      </form>
      {message && <p role="status">{message}</p>}
      {error && <p className="settings-error" role="alert">{error}</p>}
    </section>
  );
}

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error("Viewer could not read that image."));
    reader.onload = () => resolve(String(reader.result).split(",", 2)[1]);
    reader.readAsDataURL(file);
  });
}
