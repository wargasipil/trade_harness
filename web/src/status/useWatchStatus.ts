import { useEffect, useState } from 'react';
import { harness } from '../api/client';
import type { LiveStatus } from './context';

const INTERVAL_MS = 2000;
// QUIET_MS: no message for two intervals (plus slack) means the stream is
// stuck; it is dropped and dialled again (docs/api.md, "The stream").
const QUIET_MS = 2 * INTERVAL_MS + 1000;
const RETRY_MS = 2000;

// useWatchStatus keeps one WatchStatus stream open for the whole app: a
// snapshot at once, then one every 2 s. When the stream ends or goes quiet
// it reconnects after a short wait; online is false meanwhile.
export function useWatchStatus(): LiveStatus {
  const [state, setState] = useState<LiveStatus>({ online: true });

  useEffect(() => {
    let stopped = false;
    let ctl: AbortController | undefined;
    let quiet: ReturnType<typeof setTimeout> | undefined;
    let retry: ReturnType<typeof setTimeout> | undefined;

    const down = () => setState((s) => (s.online ? { ...s, online: false, since: new Date() } : s));

    const connect = async () => {
      ctl = new AbortController();
      const mine = ctl;
      const arm = () => {
        if (quiet) clearTimeout(quiet);
        quiet = setTimeout(() => mine.abort(), QUIET_MS);
      };
      arm();
      try {
        for await (const msg of harness.watchStatus({ intervalMs: INTERVAL_MS }, { signal: mine.signal })) {
          arm();
          setState({ snapshot: msg, online: true });
        }
      } catch {
        // ended by the server, the network or the quiet timer
      }
      if (quiet) clearTimeout(quiet);
      if (stopped) return;
      down();
      retry = setTimeout(() => void connect(), RETRY_MS);
    };

    void connect();
    return () => {
      stopped = true;
      ctl?.abort();
      if (quiet) clearTimeout(quiet);
      if (retry) clearTimeout(retry);
    };
  }, []);

  return state;
}
