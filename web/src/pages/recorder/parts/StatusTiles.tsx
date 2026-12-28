import { SimpleGrid } from '@chakra-ui/react';
import { Stat, StatusBadge } from '@wargasipil/san-ui-kit';
import type { GetStatusResponse } from '../../../gen/trade_harness/v1/recorder_pb';
import { fmtAge, fmtCount, fmtPrice, toDate } from '../../../lib/format';
import { connectionView, spreadOf } from '../../../lib/recorder';
import { useNow } from '../../../lib/useNow';

// StatusTiles are the four numbers at the top: the connection, the last
// tick (bid / ask, spread and age), ticks today and gaps today.
export function StatusTiles({ status, loading }: { status?: GetStatusResponse; loading: boolean }) {
  const now = useNow(1000);
  const view = connectionView(status);
  const s = status?.status;
  const tick = s?.lastTick;
  const arrival = toDate(tick?.arrival);
  const spread = spreadOf(tick?.bid, tick?.ask);
  const age = arrival ? fmtAge(now - arrival.getTime()) : undefined;
  return (
    <SimpleGrid columns={{ base: 2, lg: 4 }} gap="3">
      <Stat
        label="Connection"
        loading={loading}
        value={<StatusBadge status={view.status} label={view.label} size="lg" data-testid="connection-badge" />}
        help={s?.marketOpen ? 'Market open' : s?.hoursKnown ? 'Market closed' : undefined}
      />
      <Stat
        label="Last tick bid / ask"
        loading={loading}
        value={tick ? `${fmtPrice(tick.bid)} / ${fmtPrice(tick.ask)}` : '—'}
        help={tick ? `spread ${fmtPrice(spread)} · ${age} ago` : 'no tick yet'}
      />
      <Stat label="Ticks today" loading={loading} value={fmtCount(s?.ticksToday)} help={s?.day ? `UTC day ${s.day}` : undefined} />
      <Stat label="Gaps today" loading={loading} value={fmtCount(s?.gapsToday)} goodWhen="down" help={s?.openGap ? 'a gap is open now' : undefined} />
    </SimpleGrid>
  );
}
