import { Badge, Text } from '@chakra-ui/react';
import { type Column, StatusBadge } from '@wargasipil/san-ui-kit';
import type { Decision } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtDateTime, fmtNumber, fmtPrice, toDate } from '../../../lib/format';

export type DecisionCol = 'time' | 'outcome' | 'kind' | 'rule' | 'reason' | 'track' | 'side' | 'lots' | 'sl' | 'dayLoss';

// decisionColumns are the decisions log's columns; every one sorts.
export const decisionColumns: Column<Decision, DecisionCol>[] = [
  { key: 'time', header: 'Time', value: (d) => toDate(d.time)?.getTime() ?? 0, cell: (d) => fmtDateTime(toDate(d.time)), descFirst: true, card: 'meta' },
  {
    key: 'outcome',
    header: 'Outcome',
    value: (d) => (d.allowed ? 1 : 0),
    cell: (d) => <StatusBadge status={d.allowed ? 'passed' : 'failed'} label={d.allowed ? 'allowed' : 'refused'} size="sm" />,
    card: 'badge',
  },
  { key: 'kind', header: 'Kind', value: (d) => d.kind, cell: (d) => <Badge variant="outline">{d.kind}</Badge> },
  { key: 'rule', header: 'Rule', value: (d) => d.rule, cell: (d) => <Badge variant="subtle">{d.rule || '—'}</Badge> },
  {
    key: 'reason',
    header: 'Reason',
    value: (d) => d.reason || d.brokerError,
    cell: (d) => (
      <Text lineClamp={2} maxW="md" title={d.reason || d.brokerError}>
        {d.reason || d.brokerError || '—'}
      </Text>
    ),
    card: 'title',
  },
  { key: 'track', header: 'Track / playbook', value: (d) => `${d.track}/${d.playbook}`, cell: (d) => (d.track ? `${d.track} / ${d.playbook}` : '—') },
  { key: 'side', header: 'Side', value: (d) => d.side, cell: (d) => (d.side ? `${d.side} ${d.instrument}` : '—') },
  { key: 'lots', header: 'Lots', value: (d) => d.lots, cell: (d) => (d.lots ? fmtNumber(d.lots) : '—'), numeric: true },
  { key: 'sl', header: 'SL', value: (d) => d.sl, cell: (d) => fmtPrice(d.sl), numeric: true },
  { key: 'dayLoss', header: 'Day loss', value: (d) => d.dayLoss, cell: (d) => fmtNumber(d.dayLoss), numeric: true },
];
