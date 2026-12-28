import { Text } from '@chakra-ui/react';
import { DataTable, textMatch } from '@wargasipil/san-ui-kit';
import { ReceiptIcon } from 'lucide-react';
import { sim } from '../../../api/client';
import { NothingYet } from '../../../components/NothingYet';
import { Section } from '../../../components/Section';
import type { Trade } from '../../../gen/trade_harness/v1/sim_pb';
import { fmtCount } from '../../../lib/format';
import { collectPages } from '../../../lib/paging';
import { useLoad } from '../../../lib/useLoad';
import { type TradeCol, tradeColumns } from './tradeColumns';

const CAP = 5000;

// TradesTable shows the account's closed trades in pages of 40, sortable on
// every column, searchable by side, reason and playbook. It reads up to the
// newest 5,000 (ListTrades, 500 a call) and refreshes quietly every 15 s.
export function TradesTable({ id }: { id: string }) {
  const { data, loading } = useLoad(
    (signal) =>
      collectPages(async (pageToken, pageSize) => {
        const r = await sim.listTrades({ id, pageToken, pageSize }, { signal });
        return { items: r.trades, nextPageToken: r.nextPageToken, total: r.total };
      }, CAP),
    [id],
    15_000,
    'Could not load the trades',
  );
  const trades = data?.items ?? [];
  return (
    <Section
      title="Trades"
      hint={data ? `${fmtCount(data.total)} closed trades${data.truncated ? `; the newest ${fmtCount(CAP)} are shown` : ''}.` : undefined}
    >
      <DataTable.Root<Trade, TradeCol>
        rows={trades}
        columns={tradeColumns}
        rowKey={(t) => `${t.positionId}-${t.closeTime?.seconds}`}
        defaultSort={{ key: 'closed', desc: true }}
        search={textMatch((t) => [t.side, t.instrument, t.reason, t.strategy, t.tag, String(t.positionId)])}
        loading={loading}
        surface="plain"
        size="sm"
        label="Closed trades"
      >
        <DataTable.Toolbar>
          <DataTable.Search />
          <DataTable.FilterSheet />
        </DataTable.Toolbar>
        <DataTable.Table
          empty={
            <NothingYet size="sm" icon={<ReceiptIcon />} title="No closed trades yet">
              <Text as="span">A replay or the tick simulator adds them here.</Text>
            </NothingYet>
          }
        />
        <DataTable.Pagination />
      </DataTable.Root>
    </Section>
  );
}
