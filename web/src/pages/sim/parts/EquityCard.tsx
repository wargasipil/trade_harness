import { Text } from '@chakra-ui/react';
import { SanSkeleton } from '@wargasipil/san-ui-kit';
import { sim } from '../../../api/client';
import { LineChart } from '../../../components/charts/LineChart';
import { Section } from '../../../components/Section';
import { toDate } from '../../../lib/format';
import { useLoad } from '../../../lib/useLoad';

// EquityCard draws the account's equity and balance over time (equity.jsonl,
// thinned by the server to 600 points), refreshed quietly every 15 s.
export function EquityCard({ id, currency }: { id: string; currency: string }) {
  const { data, loading } = useLoad((signal) => sim.equityCurve({ id, maxPoints: 600 }, { signal }), [id], 15_000, 'Could not load the equity curve');
  const points = data?.points ?? [];
  const thinned = data && data.total > points.length ? ` (${points.length} of ${data.total} points)` : '';
  return (
    <Section title="Equity curve" hint={`Equity and balance in ${currency || 'the account currency'}${thinned}.`}>
      {loading ? (
        <SanSkeleton h="240px" />
      ) : points.length === 0 ? (
        <Text color="ink.muted" fontSize="sm">
          No equity points yet. A replay or the tick simulator writes them as the account trades.
        </Text>
      ) : (
        <LineChart
          label="Equity curve"
          times={points.map((p) => toDate(p.time))}
          series={[
            { name: 'Equity', values: points.map((p) => p.equity), color: 'chart.1' },
            { name: 'Balance', values: points.map((p) => p.balance), color: 'chart.2', dashed: true },
          ]}
        />
      )}
    </Section>
  );
}
