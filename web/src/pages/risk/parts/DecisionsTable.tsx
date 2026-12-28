import { Text } from '@chakra-ui/react';
import { DataTable, QuickFilter, textMatch } from '@wargasipil/san-ui-kit';
import { ScaleIcon } from 'lucide-react';
import { useState } from 'react';
import { NothingYet } from '../../../components/NothingYet';
import type { Decision } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtCount } from '../../../lib/format';
import type { DecisionFilterValue } from '../../../lib/risk';
import { useDecisions } from '../useDecisions';
import { DecisionDialog } from './DecisionDialog';
import { type DecisionCol, decisionColumns } from './decisionColumns';

// DecisionsTable is the risk engine's log (decisions.jsonl): every check,
// allowed or refused, newest first, with quick chips for allowed and
// refused. A row opens the whole logged line.
export function DecisionsTable() {
  const [filter, setFilter] = useState<DecisionFilterValue>('all');
  const [open, setOpen] = useState<Decision>();
  const { data, loading } = useDecisions(filter);
  const counts = data?.counts;
  return (
    <>
      <DataTable.Root<Decision, DecisionCol>
        rows={data?.list.items ?? []}
        columns={decisionColumns}
        rowKey={(d) => `${d.time?.seconds}.${d.time?.nanos}-${d.kind}-${d.rule}-${d.position}`}
        defaultSort={{ key: 'time', desc: true }}
        search={textMatch((d) => [d.rule, d.reason, d.kind, d.track, d.playbook, d.side, d.instrument, d.brokerError])}
        loading={loading}
        onRowClick={setOpen}
        surface="plain"
        label="Risk decisions"
      >
        <DataTable.Toolbar>
          <DataTable.Search />
          <DataTable.FilterSheet />
        </DataTable.Toolbar>
        <QuickFilter
          label="Outcome"
          value={filter}
          onValueChange={({ value }) => setFilter(value as DecisionFilterValue)}
          items={[
            { value: 'all', label: 'All', count: counts?.all },
            { value: 'allowed', label: 'Allowed', count: counts?.allowed },
            { value: 'refused', label: 'Refused', count: counts?.refused, tone: 'action' },
          ]}
        />
        <DataTable.Table
          empty={
            <NothingYet icon={<ScaleIcon />} title="No decisions yet" command="trade_harness risk check --file proposal.json">
              The engine logs every check here once a loop (or a dry run) asks it.
            </NothingYet>
          }
        />
        <DataTable.Pagination />
      </DataTable.Root>
      {data?.list.truncated && (
        <Text mt="2" fontSize="xs" color="ink.muted">
          Showing the newest {fmtCount(data.list.items.length)} of {fmtCount(data.list.total)}.
        </Text>
      )}
      <DecisionDialog decision={open} onClose={() => setOpen(undefined)} />
    </>
  );
}
