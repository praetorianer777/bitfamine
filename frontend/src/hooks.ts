import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, api } from "./api";

type Data<T> = {
  data: T | null;
  error: string | null;
  loading: boolean;
  reload: () => Promise<void>;
};

/** Loads `path` and, with `pollSeconds`, reloads it while the tab is visible. */
export function useApi<T>(path: string | null, pollSeconds?: number): Data<T> {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(path !== null);
  const latest = useRef(path);
  latest.current = path;

  const reload = useCallback(async () => {
    if (path === null) return;
    try {
      const result = await api.get<T>(path);
      if (latest.current === path) {
        setData(result);
        setError(null);
      }
    } catch (e) {
      if (latest.current === path) setError(e instanceof ApiError ? e.code : "internal");
    } finally {
      if (latest.current === path) setLoading(false);
    }
  }, [path]);

  useEffect(() => {
    setLoading(path !== null);
    void reload();
    if (!pollSeconds) return;
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") void reload();
    }, pollSeconds * 1000);
    return () => window.clearInterval(timer);
  }, [path, pollSeconds, reload]);

  return { data, error, loading, reload };
}

/** Wraps a submit handler with a busy flag and the refusal code of a failed call. */
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const run = useCallback(async <T>(action: () => Promise<T>): Promise<T | undefined> => {
    setBusy(true);
    setError(null);
    try {
      return await action();
    } catch (e) {
      setError(e instanceof ApiError ? e.code : "internal");
      return undefined;
    } finally {
      setBusy(false);
    }
  }, []);

  return { busy, error, setError, run };
}
