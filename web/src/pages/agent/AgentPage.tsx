import { Stack } from '@chakra-ui/react';
import { AppShell, DataTable, PageHeader, textMatch } from '@wargasipil/san-ui-kit';
import { MessagesSquareIcon } from 'lucide-react';
import { agent } from '../../api/client';
import { NothingYet } from '../../components/NothingYet';
import { Section } from '../../components/Section';
import type { SessionSummary } from '../../gen/trade_harness/v1/agent_pb';
import { collectPages } from '../../lib/paging';
import { hrefOf } from '../../lib/route';
import { useLoad } from '../../lib/useLoad';
import { navigate } from '../../lib/useRoute';
import { type SessionCol, sessionColumns } from './parts/sessionColumns';
import { UsageCard } from './parts/UsageCard';

// AgentPage shows today's model usage and the agent's sessions (one log per
// `chat` or loop run), newest first. A row opens its transcript. The UI
// cannot start or steer a session.
export function AgentPage() {
  const { data, loading } = useLoad(
    (signal) =>
      collectPages(async (pageToken, pageSize) => {
        const r = await agent.listSessions({ pageToken, pageSize }, { signal });
        return { items: r.sessions, nextPageToken: r.nextPageToken, total: r.total };
      }, 1000),
    [],
    10_000,
    'Could not load the sessions',
  );
  return (
    <AppShell.Page>
      <PageHeader.Root>
        <PageHeader.Title>Agent</PageHeader.Title>
        <PageHeader.Description>The model's sessions and today's calls against the daily cap.</PageHeader.Description>
      </PageHeader.Root>
      <Stack gap="5">
        <UsageCard />
        <Section title="Sessions" hint="Newest first. Click a session for its transcript.">
          <DataTable.Root<SessionSummary, SessionCol>
            rows={data?.items ?? []}
            columns={sessionColumns}
            rowKey={(s) => s.id}
            defaultSort={{ key: 'started', desc: true }}
            search={textMatch((s) => [s.id, s.firstQuestion])}
            loading={loading}
            onRowClick={(s) => navigate(hrefOf({ page: 'session', id: s.id }))}
            surface="plain"
            label="Agent sessions"
          >
            <DataTable.Toolbar>
              <DataTable.Search />
              <DataTable.FilterSheet />
            </DataTable.Toolbar>
            <DataTable.Table
              empty={
                <NothingYet icon={<MessagesSquareIcon />} title="No sessions yet" command={'trade_harness chat -p "What time is it in WIB?"'}>
                  Every chat and loop run writes its session log here.
                </NothingYet>
              }
            />
            <DataTable.Pagination />
          </DataTable.Root>
        </Section>
      </Stack>
    </AppShell.Page>
  );
}
