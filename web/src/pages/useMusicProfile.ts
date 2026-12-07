import { useEffect, useState } from "react";
import { getPlayData } from "../api/client";
import type { MusicProfile } from "../api/client";

export function useMusicProfile(filter: Record<string, string> | null, revision: number | undefined, reload: number) {
  const key = filter ? JSON.stringify(filter) : "";
  const [result, setResult] = useState<{ key: string; profile?: MusicProfile; error?: string }>();
  const [request, setRequest] = useState<{ profile: MusicProfile; offset: number }>();
  const profile = result?.key === key ? result.profile : undefined;
  const more = !!profile && request?.profile === profile;

  useEffect(() => {
    if (!key) return;
    const controller = new AbortController();
    getPlayData<MusicProfile>("library/profile", JSON.parse(key), controller.signal, revision, reload).then(profile => {
      if (!controller.signal.aborted) setResult({ key, profile });
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setResult({ key, error: error.message });
    });
    return () => controller.abort();
  }, [key, revision, reload]);

  useEffect(() => {
    if (!key || !profile || request?.profile !== profile) return;
    const controller = new AbortController();
    getPlayData<MusicProfile>("library/profile", { ...JSON.parse(key), album_offset: request.offset }, controller.signal, revision, reload).then(next => {
      const albums = new Map([...profile.albums, ...next.albums].map(album => [album.key, album]));
      if (!controller.signal.aborted) setResult({ key, profile: { ...next, albums: [...albums.values()] } });
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setResult({ key, profile, error: error.message });
    }).finally(() => {
      if (!controller.signal.aborted) setRequest(undefined);
    });
    return () => controller.abort();
  }, [key, profile, request, revision, reload]);

  return {
    profile,
    error: result?.key === key ? result.error : undefined,
    loadingMore: more,
    loadMore: () => { if (profile) setRequest({ profile, offset: profile.albums.length }); },
  };
}
