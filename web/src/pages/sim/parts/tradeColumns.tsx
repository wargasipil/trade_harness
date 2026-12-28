import { Badge } from '@chakra-ui/react';
import type { Column } from '@wargasipil/san-ui-kit';
import { Pnl } from '../../../components/Pnl';
import type { Trade } from '../../../gen/trade_harness/v1/sim_pb';
import { fmtAge, fmtDateTime, fmtNumber, fmtPrice, toDate } from '../../../lib/format';

export type TradeCol = 'closed' | 'side' | 'lots' | 'entry' | 'exit' | 'held' | 'net' | 'r' | 'reason' | 'strategy';

const ms = (t: Trade, k: 'openTime' | 'closeTime') => toDate(t[k])?.getTime() ?? 0;

// tradeColumns are the closed-trade table's columns; every one sorts.
export const tradeColumns: Column<Trade, TradeCol>[] = [
  {
    key: 'closed',
    header: 'Closed',
    value: (t) => ms(t, 'closeTime'),
    cell: (t) => fmtDateTime(toDate(t.closeTime)),
    descFirst: true,
    card: 'meta',
  },
  {
    key: 'side',
    header: 'Side',
    value: (t) => t.side,
    cell: (t) => (
      <Badge colorPalette={t.side === 'buy' ? 'blue' : 'orange'} variant="subtle">
        {t.side} {t.instrument}
      </Badge>
    ),
    card: 'title',
  },
  { key: 'lots', header: 'Lots', value: (t) => t.lots, cell: (t) => fmtNumber(t.lots), numeric: true },
  { key: 'entry', header: 'Entry', value: (t) => t.entry, cell: (t) => fmtPrice(t.entry), numeric: true },
  { key: 'exit', header: 'Exit', value: (t) => t.exit, cell: (t) => fmtPrice(t.exit), numeric: true },
  {
    key: 'held',
    header: 'Held',
    value: (t) => ms(t, 'closeTime') - ms(t, 'openTime'),
    cell: (t) => fmtAge(ms(t, 'closeTime') - ms(t, 'openTime')),
    numeric: true,
  },
  { key: 'net', header: 'Net', value: (t) => t.net, cell: (t) => <Pnl value={t.net} />, numeric: true, card: 'value' },
  { key: 'r', header: 'R', value: (t) => t.r, cell: (t) => <Pnl value={t.r} />, numeric: true },
  { key: 'reason', header: 'Exit reason', value: (t) => t.reason, cell: (t) => <Badge variant="outline">{t.reason || '—'}</Badge> },
  { key: 'strategy', header: 'Playbook', value: (t) => t.strategy || t.tag },
];
