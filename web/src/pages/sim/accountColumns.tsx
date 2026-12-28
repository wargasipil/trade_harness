import { Badge } from '@chakra-ui/react';
import { type Column, StatusBadge } from '@wargasipil/san-ui-kit';
import { Pnl } from '../../components/Pnl';
import type { SimAccount } from '../../gen/trade_harness/v1/sim_pb';
import { fmtCount, fmtDateTime, fmtMoney, toDate } from '../../lib/format';

export type AccountCol = 'id' | 'mode' | 'balance' | 'equity' | 'openPl' | 'open' | 'trades' | 'net' | 'last';

// openPl is the floating profit of the open positions: equity - balance.
export const openPl = (a: SimAccount) => a.equity - a.balance;

// accountColumns are the account list's columns; every one sorts.
export const accountColumns: Column<SimAccount, AccountCol>[] = [
  { key: 'id', header: 'Account', value: (a) => a.id, card: 'title' },
  {
    key: 'mode',
    header: 'Mode',
    value: (a) => a.mode,
    cell: (a) =>
      a.stoppedOut ? <StatusBadge status="failed" label="stopped out" size="sm" /> : <Badge variant="subtle">{a.mode}</Badge>,
    card: 'badge',
  },
  { key: 'balance', header: 'Balance', value: (a) => a.balance, cell: (a) => fmtMoney(a.balance, a.currency), numeric: true },
  { key: 'equity', header: 'Equity', value: (a) => a.equity, cell: (a) => fmtMoney(a.equity, a.currency), numeric: true, card: 'value' },
  { key: 'openPl', header: 'Open P/L', value: openPl, cell: (a) => <Pnl value={openPl(a)} />, numeric: true },
  { key: 'open', header: 'Open', value: (a) => a.open, cell: (a) => fmtCount(a.open), numeric: true },
  { key: 'trades', header: 'Trades', value: (a) => a.trades, cell: (a) => fmtCount(a.trades), numeric: true },
  { key: 'net', header: 'Net profit', value: (a) => a.netProfit, cell: (a) => <Pnl value={a.netProfit} />, numeric: true },
  {
    key: 'last',
    header: 'Market time seen',
    value: (a) => toDate(a.last)?.getTime() ?? 0,
    cell: (a) => fmtDateTime(toDate(a.last)),
    descFirst: true,
  },
];
