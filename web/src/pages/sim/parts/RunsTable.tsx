import { type Column, DataTable } from '@wargasipil/san-ui-kit';
import { HistoryIcon } from 'lucide-react';
import { NothingYet } from '../../../components/NothingYet';
import { Pnl } from '../../../components/Pnl';
import { Section } from '../../../components/Section';
import type { SimRun } from '../../../gen/trade_harness/v1/sim_pb';
import { fmtCount, fmtDateTime, fmtNumber, toDate } from '../../../lib/format';

type RunCol = 'ran' | 'playbook' | 'period' | 'risk' | 'trades' | 'missed' | 'net' | 'end';

const day = (d: Date | undefined) => (d ? d.toISOString().slice(0, 10) : '…');

const columns: Column<SimRun, RunCol>[] = [
  { key: 'ran', header: 'Ran at', value: (r) => toDate(r.ranAt)?.getTime() ?? 0, cell: (r) => fmtDateTime(toDate(r.ranAt)), descFirst: true, card: 'meta' },
  { key: 'playbook', header: 'Playbook', value: (r) => r.playbook, cell: (r) => `${r.playbook} · ${r.instrument} ${r.timeframes.join(',')}`, card: 'title' },
  {
    key: 'period',
    header: 'Period (UTC)',
    value: (r) => toDate(r.from)?.getTime() ?? 0,
    cell: (r) => `${day(toDate(r.from))} → ${day(toDate(r.to))}`,
  },
  { key: 'risk', header: 'Risk %', value: (r) => r.risk, cell: (r) => fmtNumber(r.risk, 1), numeric: true },
  { key: 'trades', header: 'Trades', value: (r) => r.trades, cell: (r) => fmtCount(r.trades), numeric: true },
  { key: 'missed', header: 'Missed', value: (r) => r.missed, cell: (r) => fmtCount(r.missed), numeric: true },
  { key: 'net', header: 'Net', value: (r) => r.netProfit, cell: (r) => <Pnl value={r.netProfit} />, numeric: true, card: 'value' },
  { key: 'end', header: 'End balance', value: (r) => r.endBalance, cell: (r) => fmtNumber(r.endBalance), numeric: true },
];

// RunsTable lists the replays that fed the account (runs.jsonl).
export function RunsTable({ runs, loading }: { runs: SimRun[]; loading: boolean }) {
  return (
    <Section title="Replays" hint="Each `sim replay` into this account, with its own result.">
      <DataTable.Root<SimRun, RunCol>
        rows={runs}
        columns={columns}
        rowKey={(r) => `${r.ranAt?.seconds}-${r.playbook}`}
        defaultSort={{ key: 'ran', desc: true }}
        loading={loading}
        surface="plain"
        size="sm"
        label="Replays"
      >
        <DataTable.Table empty={<NothingYet size="sm" icon={<HistoryIcon />} title="No replays into this account" command="trade_harness sim replay" />} />
        <DataTable.Pagination />
      </DataTable.Root>
    </Section>
  );
}
