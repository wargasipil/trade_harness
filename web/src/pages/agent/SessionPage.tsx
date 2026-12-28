import { SimpleGrid, Stack, Text } from '@chakra-ui/react';
import { AppShell, PageHeader, SanSkeleton, Stat } from '@wargasipil/san-ui-kit';
import { SearchXIcon } from 'lucide-react';
import { agent } from '../../api/client';
import { NothingYet } from '../../components/NothingYet';
import { Section } from '../../components/Section';
import { fmtCount, fmtDateTime, fmtMs, fmtUsd, toDate } from '../../lib/format';
import { hrefOf } from '../../lib/route';
import { useLoad } from '../../lib/useLoad';
import { linkProps } from '../../lib/useRoute';
import { TranscriptEntry } from './parts/TranscriptEntry';

// SessionPage is one session's transcript: every event in order (your
// question, the model's replies, tool calls and results, the answer,
// errors), refreshed every 5 s while a session may still be running.
export function SessionPage({ id }: { id: string }) {
  const back = hrefOf({ page: 'agent' });
  const { data, loading, error } = useLoad((signal) => agent.getSession({ id }, { signal }), [id], 5000, 'Could not load the session');
  const s = data?.summary;
  const missing = !loading && !data && error !== undefined;
  return (
    <AppShell.Page width="detail" back={back} title="Session">
      <PageHeader.Root>
        <PageHeader.Back {...linkProps(back)}>Agent</PageHeader.Back>
        <PageHeader.Title>Session {id}</PageHeader.Title>
        <PageHeader.Description>
          {s ? `Started ${fmtDateTime(toDate(s.started))} · last event ${fmtDateTime(toDate(s.updated))}` : <SanSkeleton h="5" w="60" />}
        </PageHeader.Description>
      </PageHeader.Root>
      {missing ? (
        <NothingYet icon={<SearchXIcon />} title={`No session ${id}`}>
          It is not in the sessions folder of this data dir.
        </NothingYet>
      ) : (
        <Stack gap="5">
          <SimpleGrid columns={{ base: 2, md: 5 }} gap="3">
            <Stat label="Questions" loading={loading} value={fmtCount(s?.questions)} />
            <Stat label="Turns" loading={loading} value={fmtCount(s?.turns)} />
            <Stat label="Model calls" loading={loading} value={fmtCount(s?.usage?.calls ?? 0)} help={`model time ${fmtMs(s?.usage?.durationMs)}`} />
            <Stat label="Cost" loading={loading} value={fmtUsd(s?.usage?.costUsd ?? 0)} />
            <Stat label="Errors" loading={loading} value={fmtCount(s?.errors)} goodWhen="down" />
          </SimpleGrid>
          <Section title="Transcript" hint={`${fmtCount(data?.events.length ?? 0)} events, in order.`}>
            {loading ? (
              <SanSkeleton h="64" />
            ) : (data?.events.length ?? 0) === 0 ? (
              <Text color="ink.muted">The log is empty.</Text>
            ) : (
              <Stack gap="4" data-testid="transcript">
                {data?.events.map((e, i) => <TranscriptEntry key={i} event={e} />)}
              </Stack>
            )}
          </Section>
        </Stack>
      )}
    </AppShell.Page>
  );
}
