import { recorder } from '../../api/client';
import type { GetStatusResponse } from '../../gen/trade_harness/v1/recorder_pb';
import { useLoad } from '../../lib/useLoad';
import { useLiveStatus } from '../../status/context';

export const DEFAULT_INSTRUMENT = 'XAUUSDm';

export interface RecorderStatusResult {
  status?: GetStatusResponse;
  loading: boolean;
}

// useRecorderStatus is the recorder status of one instrument: from the live
// stream for the default instrument (WatchStatus carries it every 2 s), by
// polling GetStatus every 2 s for any other.
export function useRecorderStatus(instrument: string): RecorderStatusResult {
  const live = useLiveStatus();
  const fromStream = instrument === DEFAULT_INSTRUMENT;
  const polled = useLoad(
    (signal) => (fromStream ? Promise.resolve(undefined) : recorder.getStatus({ instrument }, { signal })),
    [instrument, fromStream],
    fromStream ? 0 : 2000,
    'Could not read the recorder status',
  );
  if (fromStream) return { status: live.snapshot?.recorder, loading: !live.snapshot };
  return { status: polled.data, loading: polled.loading };
}
