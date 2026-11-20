import { useContext, useEffect, useState } from "react";
import { APIError, get, send } from "../api/client";
import type { ConnectionKind, ProfilePage, PublicProfile } from "../api/client";
import { listeningTime } from "../model";
import { EmptyState, fmt, SearchBox } from "./Listening";
import { StudioMode } from "./Preferences";
import { PageHeading } from "./Shell";

const connectionLabels = { followers: "Followers", following: "Following", friends: "Friends" } satisfies Record<ConnectionKind, string>;
const connectionKinds = Object.keys(connectionLabels) as ConnectionKind[];

export function personLink(username: string, kind?: ConnectionKind) {
  const query = new URLSearchParams({ username });
  if (kind) query.set("connections", kind);
  return "#people?" + query;
}

function networkLink(kind: ConnectionKind) {
  return "#people?" + new URLSearchParams({ network: kind });
}

function connectionKind(value: string | null): ConnectionKind | undefined {
  return connectionKinds.find((kind) => kind === value);
}

function ConnectionLinks({ kinds, selected, href }: {
  kinds: ConnectionKind[];
  selected?: ConnectionKind;
  href: (kind: ConnectionKind) => string;
}) {
  return <nav className="settings-actions" aria-label="Connections">
    {kinds.map(kind => <a key={kind} className="settings-button" aria-current={selected === kind ? "page" : undefined}
      href={href(kind)}>{connectionLabels[kind]}</a>)}
  </nav>;
}

export function People({ username, params }: { username: string; params: URLSearchParams }) {
  const [search, setSearch] = useState("");
  const prefix = search.trim().toLowerCase();
  const person = params.get("username");
  const network = connectionKind(params.get("network"));
  if (person) return <PublicProfilePage key={person} username={person} viewer={username} params={params} />;

  return <>
    <PageHeading title={network ? "Your connections" : "People"}>
      <a className="settings-button" href={network ? "#people" : "#profile"}>{network ? "Find people" : "My profile"}</a>
    </PageHeading>
    <div className="people-content">
      <ConnectionLinks kinds={connectionKinds} selected={network} href={networkLink} />
      {network ? <section className="listener-profile-card people-card" aria-labelledby="your-connections">
        <h2 id="your-connections">{connectionLabels[network]}</h2>
        {network === "friends" && <p>Friends are listeners who follow each other.</p>}
        <ProfileList key={network} kind={network} ownNetwork />
      </section> : <>
        <SearchBox value={search} onChange={setSearch} label="Find people by username" placeholder="Search usernames" maxLength={32} />
        <section className="listener-profile-card people-card" aria-labelledby="people-directory">
          <h2 id="people-directory">Public profiles</h2>
          <ProfileList key={prefix} prefix={prefix} />
        </section>
      </>}
    </div>
  </>;
}

function ProfileList({ username, kind, prefix, ownNetwork }: {
  username?: string; kind?: ConnectionKind; prefix?: string; ownNetwork?: boolean;
}) {
  const [page, setPage] = useState<ProfilePage>();
  const [after, setAfter] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [working, setWorking] = useState(true);
  const [error, setError] = useState("");
  const [unfollowing, setUnfollowing] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    const query: Record<string, string> = {};
    if (username) query.username = username;
    if (kind) query.kind = kind;
    if (prefix) query.prefix = prefix;
    if (after) query.after = after;
    setWorking(true);
    setError("");
    const path = ownNetwork ? "profiles/network" : kind ? "profiles/connections" : "profiles/directory";
    get<ProfilePage>(path, query, controller.signal).then(next => {
      if (controller.signal.aborted) return;
      setPage(current => ({
        ...next,
        items: after && current ? [...current.items, ...next.items] : next.items,
      }));
    }).catch((error: Error) => {
      if (controller.signal.aborted) return;
      if (error instanceof APIError && error.status === 404) setPage(undefined);
      setError(error.message);
    }).finally(() => {
      if (!controller.signal.aborted) setWorking(false);
    });
    return () => controller.abort();
  }, [username, kind, prefix, ownNetwork, after, attempt]);

  async function unfollow(target: string) {
    setUnfollowing(target);
    setError("");
    try {
      await send("profiles/follow", "PUT", { username: target, following: false });
      setPage(current => current && { ...current, items: current.items.filter(item => item.username !== target) });
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setUnfollowing("");
    }
  }

  const empty = kind === "followers" ? "No followers to show." : kind === "following" ? "No followed accounts to show." :
    kind === "friends" ? "No friends to show." : prefix ? "No public profiles match that username." : "No public profiles yet.";
  const nextAfter = page?.next_after;
  return <>
    {!!page?.items.length && <ul className="people-list">
      {page.items.map(item => <li key={item.username}>
        {item.public ? <a className="text-link" href={personLink(item.username)}>{item.username}</a> :
          <span>{item.username} <small>Private profile</small></span>}
        {ownNetwork && kind !== "followers" && <button type="button" className="settings-button" disabled={working || !!unfollowing}
          aria-label={`Unfollow ${item.username}`} onClick={() => void unfollow(item.username)}>
          {unfollowing === item.username ? "Unfollowing…" : "Unfollow"}
        </button>}
      </li>)}
    </ul>}
    {page && !page.items.length && !working && <p>{empty}</p>}
    {working && <p role="status">Loading {kind ? connectionLabels[kind].toLowerCase() : "profiles"}…</p>}
    {error && <p className="settings-error" role="alert">{error}
      {!page && <button type="button" className="text-link" onClick={() => setAttempt(value => value + 1)}>Retry</button>}
    </p>}
    {nextAfter && <button type="button" className="settings-button" disabled={working || !!unfollowing}
      onClick={() => after === nextAfter ? setAttempt(value => value + 1) : setAfter(nextAfter)}>
      Load more
    </button>}
  </>;
}

export function PublicProfilePage({ username, viewer, params }: { username: string; viewer?: string; params: URLSearchParams }) {
  const studio = useContext(StudioMode);
  const [profile, setProfile] = useState<PublicProfile>();
  const [status, setStatus] = useState<"loading" | "unavailable" | "failed" | "ready">("loading");
  const [attempt, setAttempt] = useState(0);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState("");
  const [networkRevision, setNetworkRevision] = useState(0);
  const [failedAvatar, setFailedAvatar] = useState<number>();
  useEffect(() => {
    const controller = new AbortController();
    setStatus("loading");
    get<PublicProfile>("profiles/view", { username }, controller.signal).then(result => {
      if (!controller.signal.aborted) {
        setProfile(result);
        setStatus("ready");
      }
    }).catch(error => {
      if (!controller.signal.aborted) {
        setProfile(undefined);
        const unavailable = error instanceof APIError && (error.status === 404 || error.status === 400);
        setStatus(unavailable ? "unavailable" : "failed");
      }
    });
    return () => controller.abort();
  }, [username, viewer, attempt]);

  async function toggleFollow(relationship: NonNullable<PublicProfile["relationship"]>) {
    setWorking(true);
    setError("");
    try {
      const following = !relationship.following;
      await send("profiles/follow", "PUT", { username, following });
      setProfile(current => current && { ...current, relationship: { ...relationship, following } });
      setNetworkRevision(value => value + 1);
    } catch (error) {
      if (error instanceof APIError && error.status === 404) {
        setProfile(undefined);
        setStatus("unavailable");
      } else setError((error as Error).message);
    } finally {
      setWorking(false);
    }
  }

  if (!profile || status !== "ready") return <>
    <PageHeading title="Profile">{viewer && <a className="settings-button" href="#people">Back to people</a>}</PageHeading>
    {status === "loading" ? <p role="status">Loading profile…</p> : status === "unavailable" ?
      <EmptyState title="Profile unavailable"><p>This profile may be private or no longer available.</p></EmptyState> :
      <EmptyState title="Couldn’t load profile"><button type="button" className="settings-button"
        onClick={() => setAttempt(value => value + 1)}>Retry</button></EmptyState>}
  </>;

  const { relationship, avatar_version: avatarVersion } = profile;
  const requested = connectionKind(params.get("connections"));
  const selected = requested && profile.connections.includes(requested) ? requested : undefined;
  const avatarURL = avatarVersion !== undefined && failedAvatar !== avatarVersion
    ? "/api/v1/profiles/avatar?" + new URLSearchParams({ username: profile.username, version: String(avatarVersion) }) : "";
  return <>
    <PageHeading title={profile.username}>{viewer && <a className="settings-button" href="#people">Back to people</a>}</PageHeading>
    <div className="people-content">
      <section className="listener-profile-card people-card" aria-label="Public profile">
        {(!studio || relationship || viewer === profile.username) && <div className="public-profile-header">
          {!studio && (avatarURL ? <img className="profile-picture" src={avatarURL} alt="" onError={() => setFailedAvatar(avatarVersion)} /> :
            <span className="profile-picture" aria-hidden="true">{profile.username.charAt(0).toUpperCase()}</span>)}
          <div className="settings-actions">
            {relationship && <>
              <button type="button" className={`settings-button${relationship.following ? "" : " primary"}`}
                disabled={working} onClick={() => void toggleFollow(relationship)}>
                {working ? "Saving…" : relationship.following ? "Unfollow" : "Follow"}
              </button>
              {(relationship.following || relationship.follows_you) && <span className="connection-status">
                {relationship.following && relationship.follows_you ? "Friends" : relationship.following ? "Following" : "Follows you"}
              </span>}
            </>}
            {viewer === profile.username && <a className="settings-button" href="#settings?section=profile">Profile privacy</a>}
          </div>
        </div>}
        {error && <p className="settings-error" role="alert">{error}</p>}
        {profile.bio && <div className="profile-about"><h2>About</h2><p>{profile.bio}</p></div>}
        {!!profile.connections.length && <ConnectionLinks kinds={profile.connections} selected={selected}
          href={kind => personLink(profile.username, kind)} />}
      </section>
      {selected && <section className="listener-profile-card people-card" aria-labelledby="public-connections">
        <h2 id="public-connections">{connectionLabels[selected]}</h2>
        <ProfileList key={`${selected}:${networkRevision}`} username={profile.username} kind={selected} />
      </section>}
      <SharedStats profile={profile} />
    </div>
  </>;
}

function SharedStats({ profile }: { profile: PublicProfile }) {
  const { overview, top_artists, top_albums, top_tracks, recent_listens, activity } = profile;
  const activityMax = Math.max(1, ...(activity ?? []).map(day => day.plays ?? 0));
  return <>
    {overview && <section className="listener-profile-card people-card">
      <h2>Lifetime listening</h2>
      <dl className="public-profile-totals">
        <div><dt>Plays</dt><dd>{fmt(overview.plays)}</dd></div>
        <div><dt>Artists</dt><dd>{fmt(overview.unique_artists)}</dd></div>
        <div><dt>Tracks</dt><dd>{fmt(overview.unique_tracks)}</dd></div>
        <div><dt>Listening time</dt><dd>{overview.plays && !overview.plays_with_duration && !overview.plays_with_estimated_duration
          ? "Unavailable"
          : (overview.plays_with_estimated_duration ? "≈ " : "") +
            listeningTime(overview.known_duration_seconds + overview.estimated_duration_seconds, "hours")}</dd></div>
      </dl>
    </section>}
    {activity && <section className="listener-profile-card people-card">
      <h2>Listening activity</h2>
      <p>Last 30 days · UTC</p>
      <ul className="public-profile-activity" aria-label="Daily plays">
        {activity.map(day => {
          const label = `${day.date} · ${day.plays === null ? "No data" : `${fmt(day.plays)} plays`}`;
          return <li key={day.date} title={label} aria-label={label}>
            <span style={{ height: Math.max(4, (day.plays ?? 0) / activityMax * 100) + "%" }} />
          </li>;
        })}
      </ul>
    </section>}
    {top_artists && <RankedProfileList title="Top artists" entries={top_artists.map(item => ({
      title: item.artist, plays: item.plays,
    }))} />}
    {top_albums && <RankedProfileList title="Top albums" entries={top_albums} />}
    {top_tracks && <RankedProfileList title="Top tracks" entries={top_tracks} />}
    {recent_listens && <section className="listener-profile-card people-card">
      <h2>Recent listens</h2>
      {recent_listens.length ? <ol className="people-list">
        {recent_listens.map((item, index) => <li key={index}>
          <div>{item.title}<small>{item.artists.join(", ")}</small></div>
          <time dateTime={item.played_at}>{new Date(item.played_at).toLocaleString()}</time>
        </li>)}
      </ol> : <p>No recent listens.</p>}
    </section>}
  </>;
}

function RankedProfileList({ title, entries }: { title: string; entries: { title: string; artists?: string[]; plays: number }[] }) {
  return <section className="listener-profile-card people-card">
    <h2>{title}</h2>
    {entries.length ? <ol className="people-list">{entries.map((item, index) => <li key={index}>
      <div>{item.title}{item.artists?.length ? <small>{item.artists.join(", ")}</small> : null}</div>
      <span>{fmt(item.plays)} {item.plays === 1 ? "play" : "plays"}</span>
    </li>)}</ol> : <p>No plays yet.</p>}
  </section>;
}
