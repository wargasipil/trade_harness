import { HStack, Stack, Text } from '@chakra-ui/react';
import { AppShell, PageHeader, SanSkeleton, StatusBadge } from '@wargasipil/san-ui-kit';
import { SearchXIcon } from 'lucide-react';
import { sim } from '../../api/client';
import { NothingYet } from '../../components/NothingYet';
import { fmtDateTime, toDate } from '../../lib/format';
import { hrefOf } from '../../lib/route';
import { useLoad } from '../../lib/useLoad';
import { linkProps } from '../../lib/useRoute';
import { AccountTiles } from './parts/AccountTiles';
import { EquityCard } from './parts/EquityCard';
import { OrdersTable } from './parts/OrdersTable';
import { PositionsTable } from './parts/PositionsTable';
import { RunsTable } from './parts/RunsTable';
import { TradesTable } from './parts/TradesTable';

// AccountPage is one simulated account: its numbers, open positions (tick
// accounts), pending orders, the equity curve, every closed trade (paged)
// and the replays that fed it. The account refreshes every 5 s.
export function AccountPage({ id }: { id: string }) {
  const back = hrefOf({ page: 'sim' });
  const { data, loading, error } = useLoad((signal) => sim.getAccount({ id }, { signal }), [id], 5000, `Could not load account ${id}`);
  const a = data?.account;
  const missing = !loading && !a && error !== undefined;

  return (
    <AppShell.Page width="detail" back={back} title={id}>
      <PageHeader.Root>
        <PageHeader.Back {...linkProps(back)}>Sim accounts</PageHeader.Back>
        <PageHeader.Title>Account {id}</PageHeader.Title>
        <PageHeader.Description>
          {a ? (
            <HStack gap="2" wrap="wrap" as="span">
              <StatusBadge status={a.stoppedOut ? 'failed' : 'info'} label={a.stoppedOut ? 'stopped out' : `${a.mode} mode`} />
              <Text as="span">
                {a.currency} · 1:{a.leverage} · created {fmtDateTime(toDate(a.created))}
                {a.note ? ` · ${a.note}` : ''}
              </Text>
            </HStack>
          ) : (
            <SanSkeleton h="5" w="60" />
          )}
        </PageHeader.Description>
      </PageHeader.Root>

      {missing ? (
        <NothingYet icon={<SearchXIcon />} title={`No account ${id}`} command="trade_harness sim ls">
          It may have been removed or never created.
        </NothingYet>
      ) : (
        <Stack gap="5">
          <AccountTiles account={a} loading={loading} />
          <EquityCard id={id} currency={a?.currency ?? ''} />
          <PositionsTable account={a} positions={data?.positions ?? []} loading={loading} />
          {(data?.orders.length ?? 0) > 0 && <OrdersTable orders={data?.orders ?? []} />}
          <TradesTable id={id} />
          <RunsTable runs={data?.runs ?? []} loading={loading} />
        </Stack>
      )}
    </AppShell.Page>
  );
}
