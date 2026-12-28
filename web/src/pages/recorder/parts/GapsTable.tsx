import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Badge } from '@chakra-ui/react';
import { type Column, DataTable } from '@wargasipil/san-ui-kit';
import { CheckCircleIcon } from 'lucide-react';
import { recorder } from '../../../api/client';
import { NothingYet } from '../../../components/NothingYet';
import { Section } from '../../../components/Section';
import type { Gap } from '../../../gen/trade_harness/v1/recorder_pb';
import { fmtAge, fmtTime, toDate } from '../../../lib/format';
import { useLoad } from '../../../lib/useLoad';

type GapCol = 'start' | 'end' | 'seconds' | 'open' | 'reason' | 'detail';

const columns: Column<Gap, GapCol>[] = [
  { key: 'start', header: 'Start', value: (g) => toDate(g.start)?.getTime() ?? 0, cell: (g) => fmtTime(toDate(g.start)), descFirst: true, card: 'title' },
  { key: 'end', header: 'End', value: (g) => toDate(g.end)?.getTime() ?? 0, cell: (g) => fmtTime(toDate(g.end)) },
  { key: 'seconds', header: 'Length', value: (g) => g.seconds, cell: (g) => fmtAge(g.seconds * 1000), numeric: true, card: 'value' },
  { key: 'open', header: 'Market open', value: (g) => g.openSeconds, cell: (g) => fmtAge(g.openSeconds * 1000), numeric: true },
  { key: 'reason', header: 'Reason', value: (g) => g.reason, cell: (g) => <Badge variant="subtle">{g.reason}</Badge>, card: 'badge' },
  { key: 'detail', header: 'Detail', value: (g) => g.detail },
];

// GapsTable lists today's gaps (holes in the ticks while the market was
// open) from gaps.jsonl, newest first, refreshed every 15 s.
export function GapsTable({ instrument, day }: { instrument: string; day: string }) {
  const from = day ? new Date(`${day}T00:00:00Z`) : undefined;
  const { data, loading } = useLoad(
    (signal) =>
      recorder.listGaps({ instrument, from: from ? timestampFromDate(from) : undefined, pageSize: 500 }, { signal }),
    [instrument, day],
    15_000,
    'Could not load the gaps',
  );
  return (
    <Section title="Gaps today" hint="Holes in the ticks while the market was open (UTC day). Times in your time zone.">
      <DataTable.Root<Gap, GapCol>
        rows={data?.gaps ?? []}
        columns={columns}
        rowKey={(g) => `${toDate(g.start)?.getTime()}-${g.reason}`}
        defaultSort={{ key: 'start', desc: true }}
        loading={loading}
        label="Gaps today"
        surface="plain"
        size="sm"
      >
        <DataTable.Table empty={<NothingYet size="sm" icon={<CheckCircleIcon />} title="No gaps today" />} />
        <DataTable.Pagination />
      </DataTable.Root>
    </Section>
  );
}
