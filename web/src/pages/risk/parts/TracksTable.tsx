import { type Column, DataTable } from '@wargasipil/san-ui-kit';
import type { RiskTrack } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtNumber } from '../../../lib/format';

interface TrackRow extends Pick<RiskTrack, 'maxOpen' | 'maxSpread' | 'sessionStart' | 'sessionEnd' | 'sessionStopLosses' | 'maxTradesPerSession'> {
  name: string;
}

type TrackCol = 'name' | 'open' | 'spread' | 'session' | 'stop' | 'trades';

const off = (n: number, text: string) => (n > 0 ? text : 'no limit');

const columns: Column<TrackRow, TrackCol>[] = [
  { key: 'name', header: 'Track', value: (t) => t.name, card: 'title' },
  { key: 'open', header: 'Max open', value: (t) => t.maxOpen, cell: (t) => off(t.maxOpen, String(t.maxOpen)), numeric: true },
  { key: 'spread', header: 'Max spread', value: (t) => t.maxSpread, cell: (t) => off(t.maxSpread, fmtNumber(t.maxSpread)), numeric: true },
  {
    key: 'session',
    header: 'Session',
    value: (t) => t.sessionStart,
    cell: (t) => (t.sessionStart || t.sessionEnd ? `${t.sessionStart || '…'}–${t.sessionEnd || '…'}` : 'any time'),
  },
  {
    key: 'stop',
    header: 'Stop after losses',
    value: (t) => t.sessionStopLosses,
    cell: (t) => off(t.sessionStopLosses, String(t.sessionStopLosses)),
    numeric: true,
  },
  {
    key: 'trades',
    header: 'Entries / session',
    value: (t) => t.maxTradesPerSession,
    cell: (t) => off(t.maxTradesPerSession, String(t.maxTradesPerSession)),
    numeric: true,
  },
];

// TracksTable shows the per-track limits (m15, scalp, ...).
export function TracksTable({ tracks, loading }: { tracks: { [name: string]: RiskTrack }; loading: boolean }) {
  const rows: TrackRow[] = Object.entries(tracks).map(([name, t]) => ({ name, ...t }));
  return (
    <DataTable.Root<TrackRow, TrackCol>
      rows={rows}
      columns={columns}
      rowKey={(t) => t.name}
      defaultSort={{ key: 'name' }}
      loading={loading}
      surface="plain"
      size="sm"
      label="Per-track limits"
    >
      <DataTable.Table />
    </DataTable.Root>
  );
}
