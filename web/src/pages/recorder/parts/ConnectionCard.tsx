import { Stack, Text } from '@chakra-ui/react';
import { type Fact, FactList, StatusBadge } from '@wargasipil/san-ui-kit';
import { Section } from '../../../components/Section';
import type { GetStatusResponse } from '../../../gen/trade_harness/v1/recorder_pb';
import { fmtAge, fmtDateTime, toDate } from '../../../lib/format';
import { connectionView } from '../../../lib/recorder';

// ConnectionCard says in one badge whether the recorder is connected, what
// that means, and the facts behind it from status.json.
export function ConnectionCard({ status }: { status?: GetStatusResponse }) {
  const view = connectionView(status);
  const s = status?.status;
  const candles: Fact[] = Object.entries(s?.lastCandle ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([tf, ts]) => ({ id: `candle-${tf}`, label: `Newest ${tf} candle`, value: fmtDateTime(toDate(ts)) }));
  const facts: Fact[] = [
    { label: 'Status updated', value: `${fmtAge(status?.ageMs)} ago` },
    { label: 'Recorder started', value: fmtDateTime(toDate(s?.started)) },
    { label: 'PID', value: s?.pid ? String(s.pid) : '—' },
    { label: 'Connected since', value: s?.connected ? fmtDateTime(toDate(s?.connectedSince)) : '—' },
    { label: 'Market', value: !s?.hoursKnown ? 'hours unknown' : s.marketOpen ? 'open' : 'closed' },
    ...(s?.hoursNote ? [{ label: 'Hours note', value: s.hoursNote }] : []),
    ...(candles.length ? candles : [{ label: 'Newest candle', value: '—' }]),
    ...(s?.openGap
      ? [{ label: 'Open gap', value: `${s.openGap.reason} since ${fmtDateTime(toDate(s.openGap.start))}` }]
      : []),
  ];
  return (
    <Section title="Connection" data-testid="connection-card">
      <Stack gap="3">
        <Stack gap="1.5" align="flex-start">
          <StatusBadge status={view.status} label={view.label} size="lg" />
          <Text fontSize="sm" color="ink.muted">
            {view.hint}
          </Text>
        </Stack>
        <FactList items={facts} />
      </Stack>
    </Section>
  );
}
