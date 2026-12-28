import { Badge, Text } from '@chakra-ui/react';
import { type Column, DataTable } from '@wargasipil/san-ui-kit';
import { LayersIcon } from 'lucide-react';
import { NothingYet } from '../../../components/NothingYet';
import { Pnl } from '../../../components/Pnl';
import { Section } from '../../../components/Section';
import type { Position, SimAccount } from '../../../gen/trade_harness/v1/sim_pb';
import { fmtDateTime, fmtNumber, fmtPrice, toDate } from '../../../lib/format';

type PosCol = 'id' | 'side' | 'lots' | 'entry' | 'sl' | 'tp' | 'opened' | 'profit' | 'tag';

const columns: Column<Position, PosCol>[] = [
  { key: 'id', header: '#', value: (p) => Number(p.id), cell: (p) => `#${p.id}`, card: 'meta', width: '5rem' },
  {
    key: 'side',
    header: 'Side',
    value: (p) => p.side,
    cell: (p) => (
      <Badge colorPalette={p.side === 'buy' ? 'blue' : 'orange'} variant="subtle">
        {p.side} {p.instrument}
        {p.closing ? ' · closing' : ''}
      </Badge>
    ),
    card: 'title',
  },
  { key: 'lots', header: 'Lots', value: (p) => p.lots, cell: (p) => fmtNumber(p.lots), numeric: true },
  { key: 'entry', header: 'Entry', value: (p) => p.entry, cell: (p) => fmtPrice(p.entry), numeric: true },
  { key: 'sl', header: 'SL', value: (p) => p.sl, cell: (p) => fmtPrice(p.sl), numeric: true },
  { key: 'tp', header: 'TP', value: (p) => p.tp, cell: (p) => fmtPrice(p.tp), numeric: true },
  { key: 'opened', header: 'Opened', value: (p) => toDate(p.openTime)?.getTime() ?? 0, cell: (p) => fmtDateTime(toDate(p.openTime)) },
  { key: 'profit', header: 'Profit', value: (p) => p.profit, cell: (p) => <Pnl value={p.profit} />, numeric: true, card: 'value' },
  { key: 'tag', header: 'Tag', value: (p) => p.tag },
];

// PositionsTable lists the open positions with their floating profit at
// the last saved quote. Candle accounts never have any (a replay closes
// everything at its end), which the empty state says.
export function PositionsTable({ account, positions, loading }: { account?: SimAccount; positions: Position[]; loading: boolean }) {
  const candle = account?.mode === 'candle';
  return (
    <Section title="Open positions" hint={candle ? undefined : 'Floating profit at the last saved quote, swap included.'}>
      <DataTable.Root<Position, PosCol>
        rows={positions}
        columns={columns}
        rowKey={(p) => String(p.id)}
        defaultSort={{ key: 'opened', desc: true }}
        loading={loading}
        surface="plain"
        size="sm"
        label="Open positions"
      >
        <DataTable.Table
          empty={
            <NothingYet size="sm" icon={<LayersIcon />} title="No open positions">
              {candle ? 'A candle-mode replay closes every position at its end.' : 'The account is flat.'}
            </NothingYet>
          }
        />
        <DataTable.Pagination />
      </DataTable.Root>
      {positions.length > 0 && (
        <Text mt="2" fontSize="xs" color="ink.muted">
          Positions are read from the account file; the UI cannot close or change them.
        </Text>
      )}
    </Section>
  );
}
