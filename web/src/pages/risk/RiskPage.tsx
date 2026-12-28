import { SimpleGrid, Stack } from '@chakra-ui/react';
import { AppShell, PageHeader } from '@wargasipil/san-ui-kit';
import { useState } from 'react';
import { risk } from '../../api/client';
import { Section } from '../../components/Section';
import { useLoad } from '../../lib/useLoad';
import { useNow } from '../../lib/useNow';
import { useLiveStatus } from '../../status/context';
import { DecisionsTable } from './parts/DecisionsTable';
import { KillBanner } from './parts/KillBanner';
import { KillLog } from './parts/KillLog';
import { LimitsCard } from './parts/LimitsCard';
import { TodayCard } from './parts/TodayCard';
import { TracksTable } from './parts/TracksTable';
import { TripDialog } from './parts/TripDialog';

// RiskPage shows the risk engine: the kill switch (a big banner when
// tripped, else the Trip kill switch button), today's loss and session
// counters (live from the status stream), the limits in force, the kill log
// and every decision. Tripping is the only thing the UI can change; a reset
// is CLI-only.
export function RiskPage() {
  const live = useLiveStatus();
  const now = useNow(1000);
  const [tripOpen, setTripOpen] = useState(false);
  const config = useLoad((signal) => risk.getConfig({}, { signal }), [], 30_000, 'Could not load the risk limits');
  const state = useLoad((signal) => risk.getState({ killLog: 20 }, { signal }), [], 5000, 'Could not load the risk state');
  // The stream's kill switch is newer than the polled one (every 2 s). Its
  // risk state is an empty message while there is no state.json, so
  // GetState's `found` decides whether there is a state at all.
  const kill = live.snapshot?.kill ?? state.data?.kill;
  const found = state.data?.found ?? false;
  const riskState = found ? (live.snapshot?.risk ?? state.data?.state) : undefined;

  return (
    <AppShell.Page>
      <PageHeader.Root>
        <PageHeader.Title>Risk</PageHeader.Title>
        <PageHeader.Description>
          The hard limits every entry passes. The model only proposes; this code accepts or refuses.
        </PageHeader.Description>
      </PageHeader.Root>
      <Stack gap="5">
        <KillBanner kill={kill} onTrip={() => setTripOpen(true)} />
        <SimpleGrid columns={{ base: 1, xl: 2 }} gap="5" alignItems="start">
          <Stack gap="5">
            <TodayCard
              state={riskState}
              found={state.loading || found}
              currency={config.data?.config?.currency ?? ''}
              now={now}
            />
            <KillLog events={state.data?.killLog ?? []} />
          </Stack>
          <LimitsCard config={config.data} loading={config.loading} />
        </SimpleGrid>
        <Section title="Per-track limits" hint="Each track's own limits on top of the account-wide ones.">
          <TracksTable tracks={config.data?.config?.tracks ?? {}} loading={config.loading} />
        </Section>
        <Section title="Decisions" hint="Every check of the engine, newest first. Click a row for the whole logged line.">
          <DecisionsTable />
        </Section>
      </Stack>
      <TripDialog
        open={tripOpen}
        onOpenChange={setTripOpen}
        onTripped={() => {
          setTripOpen(false);
          state.reload();
        }}
      />
    </AppShell.Page>
  );
}
