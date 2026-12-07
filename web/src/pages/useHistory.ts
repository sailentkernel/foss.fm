import { useEffect, useState } from "react";
import { getPlayData } from "../api/client";
import type { History } from "../api/client";

export function useHistory(query: Record<string, string> | null, limit: number, revision?: number) {
  const key = query ? JSON.stringify(query) : "";
  const [result, setResult] = useState<{ key: string; page?: History; error?: string }>({ key: "" });
  const [retry, setRetry] = useState(0);
  const [requested, setRequested] = useState<{ page: History; next: string }>();
  const page = result.key === key ? result.page : undefined;
  const pending = !!page && requested?.page === page;

  useEffect(() => {
    if (!key) return;
    const abort = new AbortController();
    const filter = JSON.parse(key);
    const load = () => {
      getPlayData<History>("listens", { ...filter, limit }, abort.signal, revision, retry).then((page) => {
        if (!abort.signal.aborted) setResult({ key, page });
      }).catch((err: Error) => {
        if (!abort.signal.aborted) setResult((current) => ({ key, page: current.key === key ? current.page : undefined, error: err.message }));
      });
    };
    const timer = filter.q ? setTimeout(load, 180) : undefined;
    if (!filter.q) load();
    return () => {
      clearTimeout(timer);
      abort.abort();
    };
  }, [key, limit, revision, retry]);

  useEffect(() => {
    if (!key || !page || requested?.page !== page) return;
    const abort = new AbortController();
    getPlayData<History>("listens", { ...JSON.parse(key), limit, cursor: requested.next }, abort.signal, revision, retry).then((next) => {
      if (abort.signal.aborted) return;
      if (next.next_cursor === requested.next) throw new Error("History pagination repeated a cursor. Retry the request.");
      setResult({ key, page: { ...next, items: [...new Map([...page.items, ...next.items].map((row) => [row.id, row])).values()] } });
    }).catch((err: Error) => {
      if (!abort.signal.aborted) setResult({ key, page, error: err.message });
    }).finally(() => {
      if (!abort.signal.aborted) setRequested(undefined);
    });
    return () => abort.abort();
  }, [key, limit, page, requested, revision, retry]);

  return {
    page,
    error: result.key === key ? result.error : undefined,
    busy: !!key && (pending || result.key !== key || !result.page && !result.error),
    retry: () => setRetry((value) => value + 1),
    more: () => { if (page?.next_cursor) setRequested({ page, next: page.next_cursor }); },
  };
}
