// Risk page logic: today's loss against the daily maximum, the kill
// switch's wording and the trip reason check (the server's rule: 1-500
// characters after trimming).

export interface LossView {
  // percent of the daily maximum used, 0-100 (0 when no maximum is set).
  percent: number;
  status: 'passed' | 'warning' | 'failed';
  text: string;
}

// lossView compares today's loss with the max daily loss (both in the
// account currency; a loss is a positive number).
export function lossView(dayLoss: number, maxDailyLoss: number, currency = ''): LossView {
  const unit = currency ? ` ${currency}` : '';
  const loss = Math.max(0, dayLoss);
  if (maxDailyLoss <= 0) return { percent: 0, status: 'passed', text: `${loss.toFixed(2)}${unit} lost, no daily maximum` };
  const percent = Math.min(100, Math.round((loss / maxDailyLoss) * 100));
  const status = percent >= 100 ? 'failed' : percent >= 75 ? 'warning' : 'passed';
  return { percent, status, text: `${loss.toFixed(2)} of ${maxDailyLoss.toFixed(2)}${unit} (${percent}%)` };
}

export const REASON_MAX = 500;

// reasonProblem says what is wrong with a trip reason, or '' when it is fine.
export function reasonProblem(reason: string): string {
  const r = reason.trim();
  if (r === '') return 'Say why you stop trading (it is kept in the kill log).';
  if ([...r].length > REASON_MAX) return `At most ${REASON_MAX} characters.`;
  return '';
}

// DecisionFilterValue is the decisions table's quick filter.
export type DecisionFilterValue = 'all' | 'allowed' | 'refused';

// byLabel says who tripped or reset the switch in words.
export function byLabel(by: string): string {
  switch (by) {
    case 'ui':
      return 'this web UI';
    case 'cli':
      return 'the CLI';
    case 'engine':
      return 'the risk engine';
    default:
      return by || 'unknown';
  }
}
