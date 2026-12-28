import { Box, SimpleGrid, Stack } from '@chakra-ui/react';
import { AppShell, PageHeader } from '@wargasipil/san-ui-kit';
import { RadioTowerIcon } from 'lucide-react';
import { useState } from 'react';
import { NothingYet } from '../../components/NothingYet';
import { ConnectionCard } from './parts/ConnectionCard';
import { GapsTable } from './parts/GapsTable';
import { InstrumentPicker } from './parts/InstrumentPicker';
import { LastError } from './parts/LastError';
import { M1Chart } from './parts/M1Chart';
import { StatusTiles } from './parts/StatusTiles';
import { DEFAULT_INSTRUMENT, useRecorderStatus } from './useRecorderStatus';

// RecorderPage watches `trade_harness record`: the connection badge, the
// last tick, today's counters, the last error, a small M1 chart and today's
// gaps. Everything updates by itself (the status every 2 s).
export function RecorderPage() {
  const [instrument, setInstrument] = useState(DEFAULT_INSTRUMENT);
  const { status, loading } = useRecorderStatus(instrument);
  const empty = !loading && !status?.found;

  return (
    <AppShell.Page>
      <PageHeader.Root>
        <PageHeader.Title>Recorder</PageHeader.Title>
        <PageHeader.Description>The live market recorder: ticks with arrival time, candles and gaps.</PageHeader.Description>
        <PageHeader.Actions>
          <InstrumentPicker value={instrument} onChange={setInstrument} />
        </PageHeader.Actions>
      </PageHeader.Root>

      {empty ? (
        <Box bg="surface" borderWidth="1px" borderColor="border" rounded="lg" py="10">
          <NothingYet icon={<RadioTowerIcon />} title={`No recording yet for ${instrument}`} command="trade_harness record">
            The recorder writes its status, ticks and candles under the data dir; this page shows them as soon as it runs.
            It needs the Exness API key in EXN_API_KEY and friends.
          </NothingYet>
        </Box>
      ) : (
        <Stack gap="5">
          <StatusTiles status={status} loading={loading} />
          <SimpleGrid columns={{ base: 1, xl: 5 }} gap="5" alignItems="start">
            <Box gridColumn={{ xl: 'span 2' }}>
              <ConnectionCard status={status} />
            </Box>
            <Stack gap="5" gridColumn={{ xl: 'span 3' }}>
              <M1Chart instrument={instrument} />
              <LastError status={status?.status} />
            </Stack>
          </SimpleGrid>
          <GapsTable instrument={instrument} day={status?.status?.day ?? ''} />
        </Stack>
      )}
    </AppShell.Page>
  );
}
