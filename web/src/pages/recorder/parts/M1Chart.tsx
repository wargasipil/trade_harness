import { Text } from '@chakra-ui/react';
import { SanSkeleton } from '@wargasipil/san-ui-kit';
import { recorder } from '../../../api/client';
import { CandleChart } from '../../../components/charts/CandleChart';
import { Section } from '../../../components/Section';
import { toDate } from '../../../lib/format';
import { useLoad } from '../../../lib/useLoad';

const N = 90;

// M1Chart is a small chart of the last 90 stored M1 candles (bid side),
// refreshed every 15 s (a candle is stored when its minute closes).
export function M1Chart({ instrument }: { instrument: string }) {
  const { data, loading } = useLoad(
    (signal) => recorder.candles({ instrument, timeframe: 'M1', n: N }, { signal }),
    [instrument],
    15_000,
    'Could not load the M1 candles',
  );
  const candles = (data?.candles ?? []).map((c) => ({
    time: toDate(c.time),
    open: c.bid?.open ?? 0,
    high: c.bid?.high ?? 0,
    low: c.bid?.low ?? 0,
    close: c.bid?.close ?? 0,
  }));
  return (
    <Section title="M1 candles" hint={`The last ${N} stored one-minute candles, bid side, in your time zone.`}>
      {loading ? (
        <SanSkeleton h="200px" />
      ) : candles.length === 0 ? (
        <Text color="ink.muted" fontSize="sm">
          No M1 candles stored yet. The recorder stores one when each minute closes (and backfills at its start).
        </Text>
      ) : (
        <CandleChart candles={candles} label={`${instrument} M1`} />
      )}
    </Section>
  );
}
