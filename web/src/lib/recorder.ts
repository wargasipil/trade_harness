// What the Recorder page says about the recorder's connection, from
// RecorderService.GetStatus (or the status inside WatchStatus).

import type { Status } from '@wargasipil/san-ui-kit';

// RecorderStatusLike is the part of GetStatusResponse this module reads.
export interface RecorderStatusLike {
  found: boolean;
  stale: boolean;
  status?: {
    running: boolean;
    connected: boolean;
    marketOpen: boolean;
    hoursKnown: boolean;
    lastError: string;
  };
}

export interface ConnectionView {
  // status drives the badge colour: passed = green, failed = red,
  // warning = amber, pending = grey.
  status: Status;
  label: string;
  // hint is one line under the badge saying what it means or what to run.
  hint: string;
}

// connectionView turns a status into the badge on the Recorder page.
export function connectionView(r: RecorderStatusLike | undefined): ConnectionView {
  if (!r || !r.found || !r.status) {
    return { status: 'pending', label: 'No recording', hint: 'No recording yet: run `trade_harness record`.' };
  }
  const s = r.status;
  if (!s.running) {
    return {
      status: 'failed',
      label: 'Recorder stopped',
      hint: 'The recorder is not running. Start it with `trade_harness record`.',
    };
  }
  if (r.stale) {
    return {
      status: 'failed',
      label: 'Recorder gone',
      hint: 'status.json says running but has not been rewritten for over 30 s: the process probably died. Start `trade_harness record` again.',
    };
  }
  if (!s.connected) {
    return {
      status: 'failed',
      label: 'Disconnected',
      hint: 'The recorder runs but the price stream is down; it dials again by itself.',
    };
  }
  if (s.hoursKnown && !s.marketOpen) {
    return { status: 'passed', label: 'Connected', hint: 'Connected. The market is closed now, so no ticks are expected.' };
  }
  return { status: 'passed', label: 'Connected', hint: 'Connected and receiving ticks.' };
}

// spreadOf is ask - bid, or undefined when either is missing.
export function spreadOf(bid: number | undefined, ask: number | undefined): number | undefined {
  if (!bid || !ask) return undefined;
  return Math.round((ask - bid) * 1e5) / 1e5;
}
