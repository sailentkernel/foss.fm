import { useEffect, useState } from "react";
import { get, send } from "../api/client";
import type { ProfileVisibility } from "../api/client";
import { personLink } from "./People";

type Section = ProfileVisibility["sections"][number];

const sharingGroups = [
  { name: "Profile details", options: { bio: "Bio", avatar: "Profile picture" } },
  { name: "Connections", options: { followers: "Followers", following: "Following", friends: "Friends" } },
  { name: "Listening stats", options: {
    overview: "Listening overview", top_artists: "Top artists", top_albums: "Top albums",
    top_tracks: "Top tracks", recent_listens: "Recent listens", activity: "Listening activity",
  } },
] satisfies { name: string; options: Partial<Record<Section, string>> }[];

const searchAliases: Partial<Record<Section, string>> = {
  avatar: "avatar photo image", friends: "mutual follows", overview: "totals plays listening time",
  top_tracks: "songs", recent_listens: "scrobbles playback history", activity: "daily calendar",
};

export const privacySearchItems = [
  { label: "Make my profile public", id: "profile-public", keywords: "private privacy visibility share" },
  ...sharingGroups.flatMap(group => Object.entries(group.options).map(([section, label]) => ({
    label, id: `profile-share-${section}`, keywords: `show hide share public ${group.name} ${searchAliases[section as Section] ?? ""}`,
  }))),
];

const path = "profiles/visibility";

export function useProfileVisibility() {
  const [value, setValue] = useState<ProfileVisibility>();
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setError("");
    get<ProfileVisibility>(path, {}, controller.signal).then(next => {
      if (!controller.signal.aborted) setValue(next);
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setError(error.message);
    });
    return () => controller.abort();
  }, [attempt]);
  return { value, setValue, error, retry: () => setAttempt(value => value + 1) };
}

export function ProfilePrivacy({ username }: { username: string }) {
  const { value, setValue, error: loadError, retry } = useProfileVisibility();
  const [draft, setDraft] = useState<ProfileVisibility>();
  const [working, setWorking] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");
  const current = draft ?? value;

  function update(next: ProfileVisibility) {
    setDraft(next);
    setSaved(false);
    setError("");
  }

  async function save(event: React.FormEvent) {
    event.preventDefault();
    if (!draft) return;
    setWorking(true);
    setError("");
    try {
      setValue(await send<ProfileVisibility>(path, "PUT", draft));
      setDraft(undefined);
      setSaved(true);
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setWorking(false);
    }
  }

  return <section className="settings-panel" aria-labelledby="privacy-preferences">
    <h2 id="privacy-preferences">Profile privacy</h2>
    <p>Profiles start private. Search can find public profiles by username, and anyone with the link can open them.</p>
    <form className="source-form profile-privacy-form" onSubmit={save}>
      <label className="artwork-toggle">
        <input id="profile-public" type="checkbox" checked={!!current?.public} disabled={!current || working}
          onChange={event => current && update({ ...current, public: event.target.checked })} />
        <span>Make my profile public<small>Share your username and the sections you choose below.</small></span>
      </label>
      <div className="profile-privacy-options">
        {sharingGroups.map(group => <fieldset key={group.name} disabled={!current || working}>
          <legend>{group.name}</legend>
          {Object.entries(group.options).map(([section, label]) => {
            const name = section as Section;
            const checked = !!current?.sections.includes(name);
            return <label className="artwork-toggle" key={name}>
              <input id={`profile-share-${name}`} type="checkbox" checked={checked}
                onChange={() => current && update({
                  ...current, sections: checked ? current.sections.filter(item => item !== name) : [...current.sections, name],
                })} />
              <span>{label}</span>
            </label>;
          })}
        </fieldset>)}
      </div>
      <small>Shared connection lists show public accounts. Recent listens include track names and playback times.</small>
      <div className="settings-actions">
        <button className="settings-button primary" disabled={!draft || working}>{working ? "Saving…" : "Save profile privacy"}</button>
        {value?.public && <a href={personLink(username)} className="settings-button">View public profile</a>}
      </div>
      {saved && <p role="status">Profile privacy saved.</p>}
      {!value && !loadError && <p role="status">Loading profile privacy…</p>}
      {loadError && <p role="alert" className="settings-error">{loadError}{" "}
        <button type="button" className="text-link" onClick={retry}>Retry</button>
      </p>}
      {error && <p role="alert" className="settings-error">{error}</p>}
    </form>
  </section>;
}
