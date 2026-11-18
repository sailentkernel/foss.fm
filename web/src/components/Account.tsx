import { useEffect, useState } from "react";
import { avatarImage, send } from "../api/client";
import type { Profile } from "../api/client";
import type { Season } from "../themes";
import { SeasonalAvatar } from "./SeasonalDecor";

export function AccountSettings({
  profile,
  onProfile,
  onSignOut,
  season,
}: {
  profile: Profile;
  onProfile: (profile: Profile) => void;
  onSignOut: () => void;
  season?: Season;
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
        <SeasonalAvatar season={season}>
          {picture ? <img className="profile-picture" src={picture} alt="Your profile picture" /> :
            <span className="profile-picture" aria-hidden="true">{profile.username.charAt(0).toUpperCase()}</span>}
        </SeasonalAvatar>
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
