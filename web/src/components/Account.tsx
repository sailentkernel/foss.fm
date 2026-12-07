import { useContext, useEffect, useState } from "react";
import { avatarImage, send } from "../api/client";
import type { Profile } from "../api/client";
import type { Season } from "../themes";
import { SeasonalAvatar } from "./SeasonalDecor";
import { PageHeading } from "./Shell";
import { StudioMode } from "./Preferences";
import { personLink } from "./People";
import { useProfileVisibility } from "./ProfilePrivacy";
import { DeleteAccountDialog } from "./DeleteAccountDialog";

export function useProfilePicture(profile: Profile, editing = false) {
  const studio = useContext(StudioMode);
  const show = editing || !studio;
  const [picture, setPicture] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    let url = "";
    setPicture("");
    if (show && profile.has_avatar) {
      void avatarImage(controller.signal).then((blob) => {
        if (!controller.signal.aborted) {
          url = URL.createObjectURL(blob);
          setPicture(url);
        }
      }).catch(() => { /* Initials remain available if the picture fails to load. */ });
    }
    return () => {
      controller.abort();
      if (url) URL.revokeObjectURL(url);
    };
  }, [show, profile.username, profile.avatar_version, profile.has_avatar]);

  return show ? picture : "";
}

export function AccountSettings({ profile, onSignOut }: { profile: Profile; onSignOut: () => void }) {
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const [deleting, setDeleting] = useState(false);

  async function signOut() {
    setWorking(true);
    setError("");
    try {
      await send("auth/logout", "POST", {});
      onSignOut();
    } catch (err) {
      setError((err as Error).message);
      setWorking(false);
    }
  }

  return <section className="settings-panel account-settings">
    <h2>Account</h2>
    <p>Signed in as <strong>{profile.username}</strong></p>
    <div className="settings-actions">
      <a id="account-profile" className="settings-button" href="#profile">View profile</a>
      <button id="account-sign-out" className="settings-button" disabled={working} onClick={() => void signOut()}>Sign out</button>
      <button id="account-delete" className="settings-button danger" disabled={working}
        onClick={() => setDeleting(true)}>Delete account</button>
    </div>
    {deleting && <DeleteAccountDialog username={profile.username} own onClose={() => setDeleting(false)} onDeleted={() => {
      history.replaceState(null, "", "/");
      onSignOut();
    }} />}
    {error && <p className="settings-error" role="alert">{error}</p>}
  </section>;
}

export function ListenerProfile({ profile, editing, onProfile, season }: {
  profile: Profile; editing: boolean; onProfile: (profile: Profile) => void; season?: Season;
}) {
  const studio = useContext(StudioMode);
  const picture = useProfilePicture(profile, editing);
  const { value: sharing } = useProfileVisibility();
  return <>
    <PageHeading title={editing ? "Edit profile" : "View profile"}>
      <a className="settings-button" href={editing ? "#profile" : "#edit-profile"}>{editing ? "Back to profile" : "Edit profile"}</a>
    </PageHeading>
    <section className="listener-profile-card">
      <div className="account-details">
        {(!studio || editing) && <SeasonalAvatar season={studio ? undefined : season}>
          {picture ? <img className="profile-picture" src={picture} alt="Your profile picture" /> :
            <span className="profile-picture" aria-hidden="true">{profile.username.charAt(0).toUpperCase()}</span>}
        </SeasonalAvatar>}
        <div><h2>{profile.username}</h2>
          {sharing && <p>{sharing.public ? "Public profile" : "Private profile"}</p>}
        </div>
      </div>
      {editing ? <ProfileEditor profile={profile} onProfile={onProfile} /> :
        <>
          <div className="profile-about"><h3>About</h3><p>{profile.bio || "You haven’t added a bio yet."}</p></div>
          <div className="settings-actions profile-owner-actions">
            <a className="settings-button" href="#settings?section=profile">Profile privacy</a>
            <a className="settings-button" href="#people?network=followers">Your connections</a>
            {sharing?.public && <a className="settings-button" href={personLink(profile.username)}>View public profile</a>}
          </div>
        </>}
    </section>
  </>;
}

function ProfileEditor({ profile, onProfile }: { profile: Profile; onProfile: (profile: Profile) => void }) {
  const [bio, setBio] = useState(profile.bio ?? "");
  const [file, setFile] = useState<File>();
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  async function save(update: () => Promise<Profile>, confirmation: string) {
    setWorking(true);
    setError("");
    setMessage("");
    try {
      onProfile(await update());
      setMessage(confirmation);
      return true;
    } catch (err) {
      setError((err as Error).message);
      return false;
    } finally {
      setWorking(false);
    }
  }

  async function saveBio() {
    const next = bio.trim();
    const saved = await save(() => send<Profile>("auth/profile", "PUT", { bio: next }), "Bio saved.");
    if (saved) setBio(next);
  }

  function updateAvatar(picture?: File) {
    return save(async () => {
      if (picture && picture.size > 2 * 1024 * 1024) throw new Error("Choose a JPEG or PNG up to 2 MiB.");
      const image = picture ? await readBase64(picture) : "";
      return send<Profile>("auth/avatar", "PUT", { image_base64: image });
    }, picture ? "Profile picture saved." : "Profile picture removed.");
  }

  const bioLength = Array.from(bio).length;
  return <div className="profile-edit-forms">
    <form className="source-form" onSubmit={(event) => { event.preventDefault(); void saveBio(); }}>
      <div className="profile-field">
        <label htmlFor="profile-bio">Bio</label>
        <textarea id="profile-bio" rows={4} value={bio} aria-describedby="bio-length" disabled={working}
          onChange={(event) => setBio(event.target.value)} />
        <small id="bio-length">{bioLength} / 500 characters</small>
      </div>
      <div className="settings-actions">
        <button className="settings-button primary" disabled={working || bioLength > 500 || bio.trim() === (profile.bio ?? "")}>Save bio</button>
      </div>
    </form>
    <form className="source-form" onSubmit={(event) => {
      event.preventDefault();
      if (!file) return;
      const input = event.currentTarget.elements.namedItem("avatar") as HTMLInputElement;
      void updateAvatar(file).then((saved) => {
        if (saved) {
          input.value = "";
          setFile(undefined);
        }
      });
    }}>
      <div className="profile-field">
        <label htmlFor="profile-avatar">Profile picture</label>
        <input id="profile-avatar" name="avatar" type="file" accept="image/jpeg,image/png" disabled={working}
          aria-describedby="profile-avatar-hint" onChange={(event) => setFile(event.target.files?.[0])} />
        <small id="profile-avatar-hint">JPEG or PNG, up to 2 MiB and 4 megapixels.</small>
      </div>
      <div className="settings-actions">
        <button className="settings-button primary" disabled={working || !file}>Upload picture</button>
        {profile.has_avatar && <button className="settings-button" type="button" disabled={working}
          onClick={() => void updateAvatar()}>Remove picture</button>}
      </div>
    </form>
    {message && <p role="status">{message}</p>}
    {error && <p className="settings-error" role="alert">{error}</p>}
  </div>;
}

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error("foss.fm could not read that image."));
    reader.onload = () => resolve(String(reader.result).split(",", 2)[1]);
    reader.readAsDataURL(file);
  });
}
