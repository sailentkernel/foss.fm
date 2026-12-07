import { useEffect, useState } from "react";
import { getPlayData } from "../api/client";

export function usePlayData<T>(path: string, query: Record<string, string | number> | null, revision?: number, retry = 0) {
  const key = query ? JSON.stringify(query) : "";
  const [result, setResult] = useState<{ key: string; data?: T; error?: string }>();
  useEffect(() => {
    if (!key) return;
    const controller = new AbortController();
    void getPlayData<T>(path, JSON.parse(key), controller.signal, revision, retry).then(data => {
      if (!controller.signal.aborted) setResult({ key, data });
    }).catch((error: Error) => {
      if (!controller.signal.aborted) setResult({ key, error: error.message });
    });
    return () => controller.abort();
  }, [path, key, revision, retry]);
  return result?.key === key ? result : undefined;
}
