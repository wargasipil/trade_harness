import { Badge } from '@chakra-ui/react';
import { type Fact, FactList, SanSkeleton } from '@wargasipil/san-ui-kit';
import { Section } from '../../../components/Section';
import type { GetConfigResponse } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtMoney, fmtNumber } from '../../../lib/format';

// LimitsCard shows the account-wide limits in force (config.json over the
// defaults); the per-track ones are in TracksTable. They are read-only
// here: a human edits config.json.
export function LimitsCard({ config, loading }: { config?: GetConfigResponse; loading: boolean }) {
  const c = config?.config;
  const facts: Fact[] = c
    ? [
        { label: 'Risk per trade', value: `${fmtNumber(c.riskPercent, 2)} %` },
        { label: 'Max lot', value: fmtNumber(c.maxLot) },
        { label: 'Max open (all tracks)', value: String(c.maxOpenTotal) },
        { label: 'Max daily loss', value: fmtMoney(c.maxDailyLoss, c.currency) },
        { label: 'Max quote age', value: c.maxQuoteAge || '—' },
        { label: 'Day starts', value: `${c.dayStart || '00:00'} (UTC${c.utcOffset || '+00:00'})` },
        {
          label: 'News blackout',
          value: c.news ? `${c.news.beforeMin} min before, ${c.news.afterMin} min after` : '—',
        },
        ...c.instruments.map((i) => ({
          id: `inst-${i.name}`,
          label: i.name,
          value: `contract ${i.contractSize}, lot step ${i.lotStep}, min ${i.lotMin}`,
        })),
      ]
    : [];
  return (
    <Section
      title="Limits"
      hint="In force now; edit config.json by hand to change them (the UI cannot)."
      action={config && <Badge variant="subtle">{config.fromFile ? 'from config.json' : 'defaults (no config.json)'}</Badge>}
    >
      {loading || !c ? <SanSkeleton h="56" /> : <FactList items={facts} />}
    </Section>
  );
}
