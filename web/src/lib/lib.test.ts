import assert from 'node:assert/strict';
import { test } from 'node:test';
import { candleBoxes, linePath, rangeOf, ticksOf, yOf } from './chart.ts';
import {
  fmtAge,
  fmtDateTime,
  fmtMoney,
  fmtMs,
  fmtPrice,
  fmtSigned,
  fmtUsd,
  toDate,
  trendOf,
} from './format.ts';
import { collectPages } from './paging.ts';
import { connectionView, spreadOf } from './recorder.ts';
import { byLabel, lossView, reasonProblem } from './risk.ts';
import { hrefOf, menuValueOf, parseRoute } from './route.ts';
import { entryOf, pretty, usagePercent } from './transcript.ts';

test('routes parse and round-trip', () => {
  assert.deepEqual(parseRoute('/'), { page: 'recorder' });
  assert.deepEqual(parseRoute('/recorder'), { page: 'recorder' });
  assert.deepEqual(parseRoute('/sim'), { page: 'sim' });
  assert.deepEqual(parseRoute('/sim/A%20b'), { page: 'account', id: 'A b' });
  assert.deepEqual(parseRoute('/agent/s-1/'), { page: 'session', id: 's-1' });
  assert.deepEqual(parseRoute('/risk'), { page: 'risk' });
  assert.equal(parseRoute('/risk/x').page, 'notFound');
  assert.equal(parseRoute('/nope').page, 'notFound');
  assert.equal(parseRoute('/sim/a/b').page, 'notFound');
  for (const p of ['/recorder', '/sim', '/sim/A%20b', '/risk', '/agent', '/agent/x']) {
    assert.equal(hrefOf(parseRoute(p)), p);
  }
  assert.equal(menuValueOf({ page: 'account', id: 'A' }), 'sim');
  assert.equal(menuValueOf({ page: 'session', id: 'x' }), 'agent');
  assert.equal(menuValueOf({ page: 'notFound', path: '/x' }), undefined);
});

test('timestamps', () => {
  assert.equal(toDate(undefined), undefined);
  assert.equal(toDate({ seconds: 0n, nanos: 0 }), undefined);
  assert.equal(toDate({ seconds: -62135596800n, nanos: 0 }), undefined); // Go zero time
  assert.equal(toDate({ seconds: 1798416000n, nanos: 500_000_000 })?.toISOString(), '2026-12-28T00:00:00.500Z');
  assert.equal(fmtDateTime(new Date('2026-12-28T07:03:05Z'), 'UTC'), '28 Dec 2026, 07:03:05');
});

test('numbers and money', () => {
  assert.equal(fmtPrice(2650.2), '2,650.20');
  assert.equal(fmtPrice(2776.27213), '2,776.27');
  assert.equal(fmtPrice(1.08456), '1.08456');
  assert.equal(fmtPrice(0), '—');
  assert.equal(fmtMoney(1234.5, 'USD'), '1,234.50 USD');
  assert.equal(fmtMoney(undefined, 'USD'), '—');
  assert.equal(fmtSigned(12.3), '+12.30');
  assert.equal(fmtSigned(-4), '−4.00');
  assert.equal(fmtSigned(-0.001), '0.00');
  assert.equal(trendOf(3), 'up');
  assert.equal(trendOf(-3), 'down');
  assert.equal(trendOf(0.001), 'flat');
  assert.equal(fmtUsd(0.01234), '$0.0123');
  assert.equal(fmtUsd(0), '$0.00');
});

test('durations', () => {
  assert.equal(fmtAge(4200), '4 s');
  assert.equal(fmtAge(125_000), '2 min 5 s');
  assert.equal(fmtAge(3 * 3600_000), '3 h');
  assert.equal(fmtAge(3 * 3600_000 + 12 * 60_000 + 9000), '3 h 12 min');
  assert.equal(fmtAge(2n * 86400_000n + 4n * 3600_000n), '2 d 4 h');
  assert.equal(fmtAge(-5), '—');
  assert.equal(fmtMs(850), '850 ms');
  assert.equal(fmtMs(12_400n), '12.4 s');
});

test('recorder connection badge', () => {
  const base = { running: true, connected: true, marketOpen: true, hoursKnown: true, lastError: '' };
  assert.equal(connectionView(undefined).label, 'No recording');
  assert.match(connectionView({ found: false, stale: false }).hint, /trade_harness record/);
  assert.equal(connectionView({ found: true, stale: false, status: base }).status, 'passed');
  assert.equal(connectionView({ found: true, stale: true, status: base }).status, 'failed');
  assert.equal(connectionView({ found: true, stale: false, status: { ...base, connected: false } }).label, 'Disconnected');
  assert.equal(connectionView({ found: true, stale: false, status: { ...base, running: false } }).label, 'Recorder stopped');
  assert.match(connectionView({ found: true, stale: false, status: { ...base, marketOpen: false } }).hint, /closed/);
  assert.equal(spreadOf(2650.1, 2650.3), 0.2);
  assert.equal(spreadOf(0, 1), undefined);
});

test('chart geometry', () => {
  const r = rangeOf([10, 20], 0)!;
  assert.deepEqual(r, { min: 10, max: 20 });
  assert.equal(yOf(20, r, 100), 0);
  assert.equal(yOf(10, r, 100), 100);
  assert.deepEqual(rangeOf([5, 5], 0), { min: 4.5, max: 5.5 });
  assert.equal(rangeOf([]), undefined);
  const boxes = candleBoxes(
    [
      { open: 10, high: 20, low: 10, close: 15 },
      { open: 15, high: 15, low: 10, close: 15 },
    ],
    100,
    100,
  );
  assert.equal(boxes.length, 2);
  assert.equal(boxes[0].x, 25);
  assert.equal(boxes[0].up, true);
  assert.ok(boxes[1].bodyHeight >= 1, 'a doji is still 1 px tall');
  assert.ok(boxes[0].wickTop < boxes[0].bodyTop && boxes[0].wickBottom >= boxes[0].bodyTop + boxes[0].bodyHeight - 0.01);
  assert.equal(linePath([1, 2], 100, 10, { min: 1, max: 2 }), 'M0.0,10.0L100.0,0.0');
  assert.equal(linePath([3], 50, 10), 'M0,5.0L50,5.0');
  assert.equal(linePath([], 50, 10), '');
  assert.deepEqual(ticksOf({ min: 0, max: 30 }, 4), [30, 20, 10, 0]);
});

test('transcript entries', () => {
  assert.deepEqual(entryOf('user', '{"text":"time?"}'), { kind: 'user', who: 'You', text: 'time?', code: '', isError: false });
  const m = entryOf('model', '{"tool_calls":[{"id":"1","name":"clock","args":{}}]}');
  assert.equal(m.text, 'Asks for a tool: clock');
  const c = entryOf('tool_call', '{"id":"1","name":"clock","args":{"tz":"WIB"}}');
  assert.equal(c.who, 'Tool call clock');
  assert.equal(c.code, '{\n  "tz": "WIB"\n}');
  const res = entryOf('tool_result', '{"id":"1","name":"clock","content":{"utc":"x"},"is_error":true}');
  assert.equal(res.isError, true);
  assert.equal(res.who, 'Tool error clock');
  assert.equal(entryOf('final', '{"text":"It is 14:00"}').text, 'It is 14:00');
  assert.equal(entryOf('error', '{"error":"max turns"}').isError, true);
  assert.equal(entryOf('weird', 'not json').kind, 'other');
  assert.equal(pretty('not json'), 'not json');
  assert.equal(usagePercent(30, 300), 10);
  assert.equal(usagePercent(400, 300), 100);
  assert.equal(usagePercent(5, 0), 0);
});

test('risk views', () => {
  assert.deepEqual(lossView(10, 30, 'USD'), { percent: 33, status: 'passed', text: '10.00 of 30.00 USD (33%)' });
  assert.equal(lossView(24, 30).status, 'warning');
  assert.equal(lossView(31, 30).status, 'failed');
  assert.equal(lossView(31, 30).percent, 100);
  assert.equal(lossView(-5, 30).percent, 0);
  assert.equal(lossView(3, 0).percent, 0);
  assert.notEqual(reasonProblem('   '), '');
  assert.notEqual(reasonProblem('x'.repeat(501)), '');
  assert.equal(reasonProblem(' spike on NFP '), '');
  assert.equal(byLabel('ui'), 'this web UI');
  assert.equal(byLabel(''), 'unknown');
});

test('collectPages reads until the last page or the cap', async () => {
  const all = Array.from({ length: 1234 }, (_, i) => i);
  const fetchPage = async (token: string, size: number) => {
    const from = token ? Number(token) : 0;
    const items = all.slice(from, from + size);
    const next = from + size < all.length ? String(from + size) : '';
    return { items, nextPageToken: next, total: all.length };
  };
  const full = await collectPages(fetchPage, 5000);
  assert.equal(full.items.length, 1234);
  assert.equal(full.truncated, false);
  const capped = await collectPages(fetchPage, 600);
  assert.equal(capped.items.length, 600);
  assert.equal(capped.total, 1234);
  assert.equal(capped.truncated, true);
});
