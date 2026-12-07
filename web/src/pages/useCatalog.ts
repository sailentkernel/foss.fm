import { useEffect, useState } from "react";
import { getPlayData } from "../api/client";

type Page = { items: unknown[]; next_offset: number | null; data_revision: number };
type PageRequest = { key: string; offset: number };

export function useCatalog<T extends Page>(
  kind: "albums" | "artists" | "artist-tracks", filter: Record<string, string | number> | null, revision: number | undefined, reload: number,
) {
  const key = filter ? JSON.stringify([filter, revision, reload]) : "";
  const [result, setResult] = useState<{ key: string; page?: T; request?: PageRequest; error?: string }>();
  const [requested, setRequested] = useState<PageRequest>();
  const next = requested?.key === key ? requested : undefined;
  const current = result?.key === key ? result : undefined;
  useEffect(() => {
    if (!key || current?.page && current.request === next) return;
    const controller = new AbortController();
    const [query] = JSON.parse(key);
    async function load() {
      try {
        const path = "library/" + kind;
        let page = await getPlayData<T>(path, { ...query, ...(next ? { offset: next.offset } : {}) }, controller.signal, revision, reload);
        const previous = current?.page;
        if (next && previous) {
          page = previous.data_revision === page.data_revision
            ? { ...page, items: [...previous.items, ...page.items] }
            : await getPlayData<T>(path, query, controller.signal, revision, reload);
        }
        if (!controller.signal.aborted) setResult({ key, request: next, page });
      } catch (error) {
        if (!controller.signal.aborted) setResult({ key, request: next, page: current?.page, error: (error as Error).message });
      }
    }
    void load();
    return () => controller.abort();
  }, [key, kind, next]);

  return {
    page: current?.page,
    error: current?.error,
    busy: !!key && (!current || current.request !== next),
    more: () => { if (current?.page?.next_offset != null) setRequested({ key, offset: current.page.next_offset }); },
  };
}
