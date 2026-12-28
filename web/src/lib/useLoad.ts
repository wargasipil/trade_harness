import { notify } from '@wargasipil/san-ui-kit';
import { type DependencyList, useCallback, useEffect, useRef, useState } from 'react';

export interface Loaded<T> {
  data: T | undefined;
  // loading is true while a load the user started runs (opening the page,
  // a new filter): the page shows skeletons then. Polls are silent.
  loading: boolean;
  error: unknown;
  reload(): void;
}

// useLoad runs fn when the page opens and whenever deps change, and then
// every pollMs (0 = no polling). Polls swap the data in place without a
// loader (kit guidelines, Loading rule 2). A failed load shows the kit's
// error toast with "Try again" (rule 6); a failed poll keeps the old data
// and is retried at the next poll without a toast.
export function useLoad<T>(fn: (signal: AbortSignal) => Promise<T>, deps: DependencyList, pollMs = 0, title = 'Could not load'): Loaded<T> {
  const [data, setData] = useState<T>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>();
  const [round, setRound] = useState(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;

  const reload = useCallback(() => setRound((r) => r + 1), []);

  useEffect(() => {
    const ctl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const run = async (first: boolean) => {
      try {
        const v = await fnRef.current(ctl.signal);
        if (ctl.signal.aborted) return;
        setData(v);
        setError(undefined);
      } catch (e) {
        if (ctl.signal.aborted) return;
        setError(e);
        if (first) notify.loadError({ title, error: e, onRetry: reload });
      } finally {
        if (!ctl.signal.aborted) {
          if (first) setLoading(false);
          if (pollMs > 0) timer = setTimeout(() => void run(false), pollMs);
        }
      }
    };
    setLoading(true);
    void run(true);
    return () => {
      ctl.abort();
      if (timer) clearTimeout(timer);
    };
    // deps are the caller's; fn is read through a ref.
  }, [...deps, round, pollMs]);

  return { data, loading, error, reload };
}
