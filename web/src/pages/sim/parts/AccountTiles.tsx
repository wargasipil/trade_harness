import { SimpleGrid } from '@chakra-ui/react';
import { Stat } from '@wargasipil/san-ui-kit';
import type { SimAccount } from '../../../gen/trade_harness/v1/sim_pb';
import { fmtCount, fmtMoney, fmtSigned, trendOf } from '../../../lib/format';
import { openPl } from '../accountColumns';

// AccountTiles are the account's key numbers: balance, equity, open P/L,
// net profit against the start balance, and trades.
export function AccountTiles({ account: a, loading }: { account?: SimAccount; loading: boolean }) {
  const pl = a ? openPl(a) : undefined;
  const gain = a && a.startBalance ? (a.netProfit / a.startBalance) * 100 : undefined;
  return (
    <SimpleGrid columns={{ base: 2, md: 3, xl: 5 }} gap="3">
      <Stat label="Balance" loading={loading} value={fmtMoney(a?.balance)} unit={a?.currency} help={`start ${fmtMoney(a?.startBalance)}`} />
      <Stat label="Equity" loading={loading} value={fmtMoney(a?.equity)} unit={a?.currency} help={`margin ${fmtMoney(a?.margin)}`} />
      <Stat label="Open P/L" loading={loading} value={fmtSigned(pl)} unit={a?.currency} delta={`${fmtCount(a?.open)} open`} trend={trendOf(pl)} />
      <Stat
        label="Net profit"
        loading={loading}
        value={fmtSigned(a?.netProfit)}
        unit={a?.currency}
        delta={gain === undefined ? undefined : `${fmtSigned(gain, 1)} %`}
        trend={trendOf(a?.netProfit)}
      />
      <Stat label="Closed trades" loading={loading} value={fmtCount(a?.trades)} />
    </SimpleGrid>
  );
}
