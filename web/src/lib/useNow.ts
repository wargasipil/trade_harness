import { useEffect, useState } from 'react';

// useNow is the current time in ms, refreshed every `everyMs`, for ages
// ("3 s ago") that should count up between server updates.
export function useNow(everyMs = 1000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), everyMs);
    return () => clearInterval(t);
  }, [everyMs]);
  return now;
}
