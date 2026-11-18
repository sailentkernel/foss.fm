import { useEffect, useState } from "react";
import type { ReactNode } from "react";
import { avatarImage } from "../api/client";
import type { ArtworkBatch, Profile } from "../api/client";
import type { Album } from "../model";
import type { Season } from "../themes";
import { albumLink } from "./Listening";
import { PhotoCredit } from "./Artwork";
import { StreakFlame, flameStageFor, streakDays } from "../labs/StreakFlame";
import { SeasonalAvatar } from "./SeasonalDecor";

export function ListenerHeader({ profile, period, children, albums = [], artwork, streak, season }: {
  profile: Profile; period: string; children: ReactNode; albums?: Album[]; artwork?: ArtworkBatch; streak?: number; season?: Season;
}) {
  const [picture, setPicture] = useState("");
  const [failedCovers, setFailedCovers] = useState<string[]>([]);
  const bannerAlbum = albums.find(album => {
    const item = artwork?.albums[album.listenID];
    return item?.image_url && item.mode !== "hidden" && item.state !== "hidden" && !failedCovers.includes(item.image_url);
  });
  const bannerArtwork = bannerAlbum ? artwork?.albums[bannerAlbum.listenID] : undefined;
  const bannerURL = bannerArtwork?.image_url;
  useEffect(() => {
    const controller = new AbortController();
    let url = "";
    setPicture("");
    if (profile.has_avatar) {
      void avatarImage(controller.signal).then(blob => {
        if (controller.signal.aborted) return;
        url = URL.createObjectURL(blob);
        setPicture(url);
      }).catch(() => { /* Initials remain available if the picture cannot load. */ });
    }
    return () => {
      controller.abort();
      if (url) URL.revokeObjectURL(url);
    };
  }, [profile.username, profile.has_avatar, profile.avatar_version]);

  return <header className="listener-header" data-has-artwork={Boolean(bannerURL)} data-season={season}>
    <div className="listener-banner" aria-hidden="true">
      {bannerURL && <img key={bannerURL} src={bannerURL} alt="" decoding="async"
        onError={() => setFailedCovers(previous => [...previous, bannerURL])} />}
    </div>
    <SeasonalAvatar season={season}>
      <a href="#settings" className="listener-picture" aria-label="Edit your profile picture">
        {picture ? <img src={picture} alt={`${profile.username}'s profile picture`} onError={() => setPicture("")} /> :
          <span aria-hidden="true">{Array.from(profile.username)[0]?.toUpperCase()}</span>}
      </a>
    </SeasonalAvatar>
    <div className="listener-identity">
      <div className="listener-name-row">
        <h1>{profile.username}</h1>
        {streak !== undefined && <a className="listener-streak" href="#labs/activity" aria-label={`Current streak: ${streakDays(streak)}. Open Activity history`}>
          <StreakFlame key={streak} stage={flameStageFor(streak)} motion="once" />
          <span>{streak.toLocaleString()}-day streak</span>
        </a>}
      </div>
      <p>Listening overview</p>
      <a href="#settings">Edit profile</a>
    </div>
    <div className="listener-period"><span>{period}</span>{children}</div>
    <div className="listener-banner-credit">
      {bannerURL && bannerAlbum && <>
        <a href={albumLink(bannerAlbum.key, bannerAlbum.title)} aria-label={`Banner album: ${bannerAlbum.title}`}>{bannerAlbum.title}</a>
        <PhotoCredit item={bannerArtwork} />
      </>}
    </div>
  </header>;
}
