import { useContext, useLayoutEffect, useState } from "react";
import type { ReactNode } from "react";
import { SearchBox } from "./Listening";
import { artworkShapes, interfaceShapes, StudioMode } from "./Preferences";
import { privacySearchItems } from "./ProfilePrivacy";

type Setting = { label: string; id: string; keywords?: string };
type Group = { key: string; title: string; settings: readonly Setting[] };

const artworkShapeNames = Object.values(artworkShapes).join(" ");

const groups = [
  { key: "appearance", title: "Appearance", settings: [
    { label: "Interface style", id: "appearance-style", keywords: "material you classic studio" },
    { label: "Light or dark mode", id: "theme-mode", keywords: "system automatic" },
    { label: "Theme", id: "appearance-theme", keywords: "palette seasonal" },
    { label: "Font", id: "appearance-font", keywords: "text typeface" },
    { label: "Interface shape", id: "interface-shape", keywords: "buttons menus controls " + Object.values(interfaceShapes).join(" ") },
    { label: "Custom colors", id: "appearance-colors", keywords: "accent background text foreground contrast" },
    { label: "Reset appearance", id: "appearance-reset", keywords: "defaults" },
  ] },
  { key: "navigation", title: "Navigation", settings: [
    { label: "Navigation layout", id: "navigation-layout", keywords: "sidebar top bottom bar" },
    { label: "Navigation color", id: "navigation-color", keywords: "theme color" },
  ] },
  { key: "artwork", title: "Artwork", settings: [
    { label: "Artist and profile photo shape", id: "artist-artwork-shape", keywords: "avatar pfp picture " + artworkShapeNames },
    { label: "Album cover shape", id: "album-artwork-shape", keywords: artworkShapeNames },
  ] },
  { key: "history", title: "Listening history", settings: [
    { label: "Display timezone", id: "history-timezone", keywords: "time zone utc offset" },
    { label: "Online artwork", id: "history-artwork", keywords: "lookup musicbrainz covers" },
    { label: "Import listening history", id: "import-history-files", keywords: "maloja spotify last.fm lastfm csv json zip" },
  ] },
  { key: "navidrome", title: "Navidrome", settings: [
    { label: "ListenBrainz base URL", id: "navidrome-url", keywords: "scrobble receiver" },
    { label: "Manage API keys", id: "navidrome-key", keywords: "generate reveal copy delete revoke token scrobble" },
  ] },
  { key: "labs", title: "Labs", settings: [
    { label: "Remember Labs choices", id: "labs-remember", keywords: "timeframes display save" },
  ] },
  { key: "profile", title: "Profile privacy", settings: privacySearchItems },
  { key: "account", title: "Account", settings: [
    { label: "View or edit profile", id: "account-profile", keywords: "change bio avatar picture" },
    { label: "Sign out", id: "account-sign-out", keywords: "logout log out" },
    { label: "Delete account", id: "account-delete", keywords: "remove erase" },
  ] },
] as const satisfies readonly Group[];

export function PreferencesMenu({ section, onSelect, panels, isAdmin }: {
  section: string | null;
  onSelect: (key: string) => void;
  panels: Record<(typeof groups)[number]["key"], ReactNode>;
  isAdmin: boolean;
}) {
  const studio = useContext(StudioMode);
  const active = groups.find(group => group.key === section) ?? groups[0];
  const [search, setSearch] = useState("");
  const [target, setTarget] = useState<{ group: string; id: string }>();
  const terms = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const results = terms.length ? groups.flatMap(group => {
    if (studio && group.key === "artwork") return [];
    const settings: Setting[] = [...group.settings];
    if (group.key === "account" && isAdmin) settings.push({ label: "Open administration", id: "account-admin", keywords: "admin server" });
    return settings.filter(item => {
      const text = `${group.title} ${item.label} ${item.keywords ?? ""}`.toLowerCase();
      return terms.every(term => text.includes(term));
    }).map(item => ({ ...item, group }));
  }) : [];

  useLayoutEffect(() => {
    if (!target || target.group !== active.key) return;
    const element = document.getElementById(target.id);
    const control = "input, select, button, a, summary";
    const focus = element?.matches(control) ? element : element?.querySelector<HTMLElement>(control);
    (element ?? document.getElementById(`preferences-${active.key}`))?.scrollIntoView?.({ block: "center" });
    focus?.focus({ preventScroll: true });
    setTarget(undefined);
  }, [target, active.key]);

  function select(key: string, id?: string) {
    setSearch("");
    if (id) setTarget({ group: key, id });
    onSelect(key);
  }

  return <>
    <div className="preferences-tools">
      <SearchBox value={search} onChange={setSearch} label="Search settings" placeholder="Search settings" />
      <nav className="settings-actions" aria-label="Preference sections">
        {groups.map(group => <button key={group.key} type="button" className="settings-button"
          aria-pressed={!terms.length && active.key === group.key} onClick={() => select(group.key)}>
          {group.title}
        </button>)}
      </nav>
    </div>
    {!!terms.length && <section className="preferences-results" aria-label="Matching settings">
      {results.length ? <ul className="people-list">{results.map(item => <li key={item.id}>
        <button type="button" className="text-link" onClick={() => select(item.group.key, item.id)}>
          {item.label}{" "}<small>{item.group.title}</small>
        </button>
      </li>)}</ul> : <p role="status">No settings match “{search.trim()}”.</p>}
    </section>}
    {groups.map(group => <div className="preferences preferences-group" key={group.key}
      id={`preferences-${group.key}`} hidden={!!terms.length || active.key !== group.key}>
      {(group.key !== "navidrome" || (!terms.length && active.key === group.key)) && panels[group.key]}
    </div>)}
  </>;
}
