import { Code } from '@chakra-ui/react';
import { AppShell, DataTable, PageHeader, textMatch } from '@wargasipil/san-ui-kit';
import { WalletIcon } from 'lucide-react';
import { sim } from '../../api/client';
import { NothingYet } from '../../components/NothingYet';
import type { SimAccount } from '../../gen/trade_harness/v1/sim_pb';
import { hrefOf } from '../../lib/route';
import { useLoad } from '../../lib/useLoad';
import { navigate } from '../../lib/useRoute';
import { type AccountCol, accountColumns } from './accountColumns';

// AccountsPage lists the simulated accounts (the only broker there is):
// balance, equity, open P/L and trades, refreshed every 5 s. A row opens
// the account.
export function AccountsPage() {
  const { data, loading } = useLoad((signal) => sim.listAccounts({}, { signal }), [], 5000, 'Could not load the accounts');
  return (
    <AppShell.Page>
      <PageHeader.Root>
        <PageHeader.Title>Sim accounts</PageHeader.Title>
        <PageHeader.Description>
          Virtual accounts of the simulator. Nothing here is real money; the UI cannot create or trade them.
        </PageHeader.Description>
      </PageHeader.Root>
      <DataTable.Root<SimAccount, AccountCol>
        rows={data?.accounts ?? []}
        columns={accountColumns}
        rowKey={(a) => a.id}
        defaultSort={{ key: 'id' }}
        search={textMatch((a) => [a.id, a.mode, a.note])}
        loading={loading}
        onRowClick={(a) => navigate(hrefOf({ page: 'account', id: a.id }))}
        label="Simulated accounts"
      >
        <DataTable.Toolbar>
          <DataTable.Search />
          <DataTable.FilterSheet />
        </DataTable.Toolbar>
        <DataTable.Table
          empty={
            <NothingYet icon={<WalletIcon />} title="No simulated accounts yet">
              Create one with <Code>trade_harness sim new A</Code>, then fill it with a replay:{' '}
              <Code>trade_harness sim replay A -p moving_average --from 2026-01-02</Code>.
            </NothingYet>
          }
        />
        <DataTable.Pagination />
      </DataTable.Root>
    </AppShell.Page>
  );
}
