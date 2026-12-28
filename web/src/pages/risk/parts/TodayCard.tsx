import { Badge, HStack, Progress, Stack, Text } from '@chakra-ui/react';
import { type Fact, FactList, SanSkeleton, StatusBadge } from '@wargasipil/san-ui-kit';
import { Section } from '../../../components/Section';
import type { RiskState } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtAge, fmtDateTime, fmtMoney, toDate } from '../../../lib/format';
import { lossView } from '../../../lib/risk';

const palette = { passed: 'green', warning: 'orange', failed: 'red' } as const;

// TodayCard shows today's state from state.json (live, from the status
// stream): the day's loss against the maximum as a bar, entries today and
// each track's session counters.
export function TodayCard({ state, found, currency, now }: { state?: RiskState; found: boolean; currency: string; now: number }) {
  if (!found) {
    return (
      <Section title="Today">
        <Text color="ink.muted" fontSize="sm">
          No day state yet (no state.json). The risk engine writes it when it guards a running loop; dry runs
          (<code>trade_harness risk check</code>) only log their decision.
        </Text>
      </Section>
    );
  }
  if (!state) return <SanSkeleton h="56" />;
  const loss = lossView(state.dayLoss, state.maxDailyLoss, currency);
  const updated = toDate(state.updated);
  const facts: Fact[] = [
    { label: 'Day', value: `${state.day} (from ${fmtDateTime(toDate(state.dayStart))})` },
    { label: 'Equity at day start', value: fmtMoney(state.dayStartEquity, currency) },
    { label: 'Equity at last check', value: fmtMoney(state.equity, currency) },
    { label: 'Entries today', value: String(state.entriesToday) },
    { label: 'Last check', value: updated ? `${fmtAge(now - updated.getTime())} ago` : '—' },
  ];
  const sessions = Object.entries(state.sessions).sort(([a], [b]) => a.localeCompare(b));
  return (
    <Section title="Today" hint="From state.json, written at every check.">
      <Stack gap="4">
        <Stack gap="1.5">
          <HStack justify="space-between">
            <Text fontWeight="medium" color="ink">
              Daily loss
            </Text>
            <Text fontVariantNumeric="tabular-nums" color="ink" data-testid="day-loss">
              {loss.text}
            </Text>
          </HStack>
          <Progress.Root value={loss.percent} colorPalette={palette[loss.status]} size="lg" aria-label="Daily loss used">
            <Progress.Track>
              <Progress.Range />
            </Progress.Track>
          </Progress.Root>
        </Stack>
        <FactList items={facts} />
        {sessions.length > 0 && (
          <Stack gap="2">
            <Text fontWeight="medium" color="ink">
              Sessions
            </Text>
            {sessions.map(([track, s]) => (
              <HStack key={track} gap="2" wrap="wrap" fontSize="sm">
                <Badge variant="subtle">{track}</Badge>
                <Text color="ink.muted">{s.key}</Text>
                <Text color="ink">
                  {s.trades} entries · {s.consecutiveLosses} losses in a row
                </Text>
                {s.stopped && <StatusBadge status="failed" label="session stopped" size="sm" />}
              </HStack>
            ))}
          </Stack>
        )}
      </Stack>
    </Section>
  );
}
