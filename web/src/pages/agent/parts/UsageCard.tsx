import { Alert, HStack, Progress, SimpleGrid, Stack, Text } from '@chakra-ui/react';
import { SanSkeleton, Stat } from '@wargasipil/san-ui-kit';
import { agent } from '../../../api/client';
import { Section } from '../../../components/Section';
import { fmtCount, fmtDateTime, fmtMs, fmtUsd, toDate } from '../../../lib/format';
import { usagePercent } from '../../../lib/transcript';
import { useLoad } from '../../../lib/useLoad';
import { useLiveStatus } from '../../../status/context';

// UsageCard is today's model use: calls against the daily cap (the count
// is live from the status stream), the rate-limit backoff if one is on,
// and what today's logged calls took (tokens, cost, time).
export function UsageCard() {
  const live = useLiveStatus();
  const { data, loading } = useLoad((signal) => agent.getUsage({}, { signal }), [], 10_000, 'Could not load the usage');
  const calls = live.snapshot?.callsToday ?? data?.callsToday ?? 0;
  const max = live.snapshot?.maxCallsPerDay ?? data?.maxCallsPerDay ?? 0;
  const pct = usagePercent(calls, max);
  const cooldown = toDate(data?.cooldownUntil);
  const logged = data?.logged;
  return (
    <Section title="Usage today" hint={data?.day ? `Local day ${data.day}. The cap is serve's --max-calls-per-day.` : undefined}>
      {loading ? (
        <SanSkeleton h="40" />
      ) : (
        <Stack gap="4">
          <Stack gap="1.5">
            <HStack justify="space-between">
              <Text fontWeight="medium" color="ink">
                Model calls
              </Text>
              <Text fontVariantNumeric="tabular-nums" color="ink" data-testid="calls-today">
                {max > 0 ? `${fmtCount(calls)} of ${fmtCount(max)} (${pct}%)` : `${fmtCount(calls)} (no daily cap)`}
              </Text>
            </HStack>
            <Progress.Root value={pct} colorPalette={pct >= 100 ? 'red' : pct >= 80 ? 'orange' : 'brand'} size="lg" aria-label="Daily calls used">
              <Progress.Track>
                <Progress.Range />
              </Progress.Track>
            </Progress.Root>
          </Stack>
          {cooldown && cooldown.getTime() > Date.now() && (
            <Alert.Root status="warning">
              <Alert.Indicator />
              <Alert.Content>
                <Alert.Title>Backing off after a rate limit until {fmtDateTime(cooldown)}</Alert.Title>
                {data?.lastLimit && <Alert.Description>{data.lastLimit}</Alert.Description>}
              </Alert.Content>
            </Alert.Root>
          )}
          <SimpleGrid columns={{ base: 2, md: 4 }} gap="3">
            <Stat size="sm" label="Logged calls" value={fmtCount(logged?.calls)} />
            <Stat size="sm" label="Tokens in / out" value={`${fmtCount(logged?.inputTokens)} / ${fmtCount(logged?.outputTokens)}`} />
            <Stat size="sm" label="Cost" value={fmtUsd(logged?.costUsd)} />
            <Stat size="sm" label="Call time avg / max" value={`${fmtMs(data?.avgDurationMs)} / ${fmtMs(data?.maxDurationMs)}`} />
          </SimpleGrid>
        </Stack>
      )}
    </Section>
  );
}
