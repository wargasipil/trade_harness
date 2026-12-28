import { Badge } from '@chakra-ui/react';
import { type Column, DataTable } from '@wargasipil/san-ui-kit';
import { Section } from '../../../components/Section';
import type { Order } from '../../../gen/trade_harness/v1/sim_pb';
import { fmtDateTime, fmtNumber, fmtPrice, toDate } from '../../../lib/format';

type OrderCol = 'id' | 'kind' | 'side' | 'lots' | 'price' | 'sl' | 'tp' | 'placed' | 'fill';

const columns: Column<Order, OrderCol>[] = [
  { key: 'id', header: '#', value: (o) => Number(o.id), cell: (o) => `#${o.id}`, card: 'meta' },
  { key: 'kind', header: 'Kind', value: (o) => `${o.kind} ${o.type}`, cell: (o) => <Badge variant="subtle">{`${o.kind} ${o.type}`.trim()}</Badge>, card: 'badge' },
  { key: 'side', header: 'Side', value: (o) => o.side, cell: (o) => `${o.side} ${o.instrument}`, card: 'title' },
  { key: 'lots', header: 'Lots', value: (o) => o.lots, cell: (o) => fmtNumber(o.lots), numeric: true },
  { key: 'price', header: 'Price', value: (o) => o.price, cell: (o) => fmtPrice(o.price), numeric: true },
  { key: 'sl', header: 'SL', value: (o) => o.sl, cell: (o) => fmtPrice(o.sl), numeric: true },
  { key: 'tp', header: 'TP', value: (o) => o.tp, cell: (o) => fmtPrice(o.tp), numeric: true },
  { key: 'placed', header: 'Placed', value: (o) => toDate(o.placed)?.getTime() ?? 0, cell: (o) => fmtDateTime(toDate(o.placed)) },
  { key: 'fill', header: 'Fills after', value: (o) => toDate(o.fillAfter)?.getTime() ?? 0, cell: (o) => fmtDateTime(toDate(o.fillAfter)) },
];

// OrdersTable lists requests the tick simulator has accepted but not filled
// yet (its latency model). It only shows when there are any.
export function OrdersTable({ orders }: { orders: Order[] }) {
  return (
    <Section title="Pending orders" hint="Sent but not filled yet (the simulator's latency).">
      <DataTable.Root<Order, OrderCol>
        rows={orders}
        columns={columns}
        rowKey={(o) => String(o.id)}
        defaultSort={{ key: 'placed', desc: true }}
        surface="plain"
        size="sm"
        label="Pending orders"
      >
        <DataTable.Table />
      </DataTable.Root>
    </Section>
  );
}
