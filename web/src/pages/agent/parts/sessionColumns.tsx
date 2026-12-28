import type { Column } from '@wargasipil/san-ui-kit';
import { StatusBadge } from '@wargasipil/san-ui-kit';
import type { SessionSummary } from '../../../gen/trade_harness/v1/agent_pb';
import { fmtCount, fmtDateTime, fmtUsd, toDate } from '../../../lib/format';

export type SessionCol = 'started' | 'question' | 'questions' | 'turns' | 'calls' | 'cost' | 'errors' | 'updated';

// sessionColumns are the session list's columns; every one sorts.
export const sessionColumns: Column<SessionSummary, SessionCol>[] = [
  {
    key: 'started',
    header: 'Started',
    value: (s) => toDate(s.started)?.getTime() ?? 0,
    cell: (s) => fmtDateTime(toDate(s.started)),
    descFirst: true,
    card: 'meta',
  },
  { key: 'question', header: 'First question', value: (s) => s.firstQuestion, cell: (s) => s.firstQuestion || '—', card: 'title' },
  { key: 'questions', header: 'Questions', value: (s) => s.questions, cell: (s) => fmtCount(s.questions), numeric: true },
  { key: 'turns', header: 'Turns', value: (s) => s.turns, cell: (s) => fmtCount(s.turns), numeric: true },
  { key: 'calls', header: 'Model calls', value: (s) => s.usage?.calls ?? 0, cell: (s) => fmtCount(s.usage?.calls ?? 0), numeric: true },
  { key: 'cost', header: 'Cost', value: (s) => s.usage?.costUsd ?? 0, cell: (s) => fmtUsd(s.usage?.costUsd ?? 0), numeric: true, card: 'value' },
  {
    key: 'errors',
    header: 'Errors',
    value: (s) => s.errors,
    cell: (s) => (s.errors > 0 ? <StatusBadge status="failed" label={`${s.errors}`} size="sm" /> : '0'),
    numeric: true,
    card: 'badge',
  },
  {
    key: 'updated',
    header: 'Last event',
    value: (s) => toDate(s.updated)?.getTime() ?? 0,
    cell: (s) => fmtDateTime(toDate(s.updated)),
    descFirst: true,
  },
];
