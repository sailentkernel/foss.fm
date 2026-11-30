import { useContext, useState } from "react";
import type { ReactNode } from "react";
import { useProfilePicture } from "./Account";
import type { ArtworkBatch, Profile } from "../api/client";
import type { Album } from "../model";
import type { Season } from "../themes";
import { albumLink } from "./Listening";
import { PhotoCredit } from "./Artwork";
import { StreakFlame, flameStageFor, streakDays } from "../labs/StreakFlame";
import { SeasonalAvatar } from "./SeasonalDecor";
import { StudioMode } from "./Preferences";

export function ListenerHeader({ profile, period, children, albums = [], artwork, streak, season }: {
  profile: Profile; period: string; children: ReactNode; albums?: Album[]; artwork?: ArtworkBatch; streak?: number; season?: Season;
}) {
  const studio = useContext(StudioMode);
  const picture = useProfilePicture(profile);
  const [failedCovers, setFailedCovers] = useState<string[]>([]);
  const bannerAlbum = studio ? undefined : albums.find(album => {
    const item = artwork?.albums[album.listenID];
    return item?.image_url && item.mode !== "hidden" && item.state !== "hidden" && !failedCovers.includes(item.image_url);
  });
  const bannerArtwork = bannerAlbum ? artwork?.albums[bannerAlbum.listenID] : undefined;
  const bannerURL = bannerArtwork?.image_url;

  return <header className="listener-header" data-has-artwork={Boolean(bannerURL)} data-season={season}>
    {!studio && <div className="listener-banner" aria-hidden="true">
      {bannerURL && <img key={bannerURL} src={bannerURL} alt="" decoding="async"
        onError={() => setFailedCovers(previous => [...previous, bannerURL])} />}
    </div>}
    {!studio && <SeasonalAvatar season={season}>
      <a href="#profile" className="listener-picture" aria-label="Open your profile">
        <span className="listener-picture-content">
          {picture ? <img src={picture} alt={`${profile.username}'s profile picture`} /> :
            <span aria-hidden="true">{Array.from(profile.username)[0]?.toUpperCase()}</span>}
        </span>
      </a>
    </SeasonalAvatar>}
    <div className="listener-identity">
      <div className="listener-name-row">
        <h1>{profile.username}</h1>
        {streak !== undefined && <a className="listener-streak" data-active={streak > 0} href="#labs/activity" aria-label={`Current streak: ${streakDays(streak)}. Open Activity history`}>
          {!studio && <StreakFlame key={streak} stage={flameStageFor(streak)} motion="once" />}
          <span>{streak.toLocaleString()}-day streak</span>
        </a>}
      </div>
      <p>Listening overview</p>
      <a href="#profile">View profile</a>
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
