import { createContext, useContext } from 'react';
import type { WatchStatusResponse } from '../gen/trade_harness/v1/harness_pb';

// LiveStatus is what HarnessService.WatchStatus last sent, shared by the
// frame (kill switch badge, connection line) and the pages.
export interface LiveStatus {
  // snapshot is the newest message; undefined until the first one.
  snapshot?: WatchStatusResponse;
  // online is false while the stream is down (the server stopped, the
  // network is gone); the app then reconnects every few seconds.
  online: boolean;
  // since is when the stream went down (for "offline for 12 s").
  since?: Date;
}

export const LiveStatusContext = createContext<LiveStatus>({ online: true });

export const useLiveStatus = () => useContext(LiveStatusContext);
