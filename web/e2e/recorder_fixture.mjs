// Writes the recorder's file layout (docs/recorder.md) for the e2e data
// dir: status.json, today's ticks, M1 candles and gaps. `trade_harness
// record` needs live Exness keys, so these files are written by hand in its
// format (the server reads them with the recorder's own reader).
import fs from 'node:fs';
import path from 'node:path';

const INST = 'XAUUSDm';

const iso = (ms) => new Date(ms).toISOString();
const day = (ms) => iso(ms).slice(0, 10);
const month = (ms) => iso(ms).slice(0, 7);

// seedRecorder (re)writes the files with `now` as the newest moment, so the
// status is fresh (the server calls a status older than 30 s stale).
export function seedRecorder(data, now) {
  const dir = path.join(data, 'market', INST);
  const t = now.getTime();
  const minute = Math.floor(t / 60_000) * 60_000;

  // M1 candles: the last 120 closed minutes, a gentle random walk.
  let seed = 7;
  const rnd = () => ((seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648);
  const rows = new Map();
  let px = 2648;
  for (let i = 120; i >= 1; i--) {
    const at = minute - i * 60_000;
    const o = px;
    const c = o + (rnd() - 0.48) * 1.4;
    const hi = Math.max(o, c) + rnd() * 0.5;
    const lo = Math.min(o, c) - rnd() * 0.5;
    const f = (v) => v.toFixed(2);
    const line = `${iso(at).replace('.000Z', 'Z')},${f(o)},${f(hi)},${f(lo)},${f(c)},${f(o + 0.2)},${f(hi + 0.2)},${f(lo + 0.2)},${f(c + 0.2)},${40 + Math.floor(rnd() * 60)}`;
    const m = month(at);
    if (!rows.has(m)) rows.set(m, []);
    rows.get(m).push(line);
    px = c;
  }
  const cdir = path.join(dir, 'candles', 'M1');
  fs.mkdirSync(cdir, { recursive: true });
  for (const [m, lines] of rows) {
    fs.writeFileSync(path.join(cdir, `${m}.csv`), 'time,bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,volume\n' + lines.join('\n') + '\n');
  }

  // Ticks of the last minute.
  const tdir = path.join(dir, 'ticks');
  fs.mkdirSync(tdir, { recursive: true });
  const ticks = [];
  for (let i = 60; i >= 1; i--) {
    const at = t - i * 1000;
    const bid = +(px + (rnd() - 0.5) * 0.4).toFixed(2);
    ticks.push({ time: iso(at - 40), arrival: iso(at), bid, ask: +(bid + 0.21).toFixed(2) });
  }
  fs.writeFileSync(path.join(tdir, `${day(t)}.jsonl`), ticks.map((x) => JSON.stringify(x)).join('\n') + '\n');

  // Three gaps today (only those that started today, UTC).
  const dayStart = Date.parse(`${day(t)}T00:00:00Z`);
  const gaps = [
    { start: Math.max(dayStart, t - 5 * 3600_000), secs: 95, reason: 'disconnected', detail: 'websocket closed: 1006' },
    { start: Math.max(dayStart, t - 3 * 3600_000), secs: 42, reason: 'no_ticks', detail: 'no tick for 42s while open' },
    { start: Math.max(dayStart, t - 40 * 60_000), secs: 12, reason: 'stale', detail: 'no message for 12s; dialled again' },
  ].map((g) => ({
    instrument: INST,
    start: iso(g.start),
    end: iso(g.start + g.secs * 1000),
    seconds: g.secs,
    open_seconds: g.secs,
    reason: g.reason,
    detail: g.detail,
  }));
  fs.writeFileSync(path.join(dir, 'gaps.jsonl'), gaps.map((g) => JSON.stringify(g)).join('\n') + '\n');

  const last = ticks[ticks.length - 1];
  const status = {
    instrument: INST,
    updated: iso(t - 1500),
    started: iso(t - 6 * 3600_000),
    pid: 4242,
    running: true,
    connected: true,
    connected_since: iso(t - 35 * 60_000),
    market_open: true,
    hours_known: true,
    last_tick: last,
    day: day(t),
    ticks_today: 81234,
    gaps_today: gaps.length,
    last_candle: { M1: iso(minute - 60_000), M15: iso(Math.floor(t / 900_000) * 900_000 - 900_000) },
    last_error: 'token refresh failed: context deadline exceeded (retried)',
    last_error_at: iso(t - 41 * 60_000),
  };
  fs.writeFileSync(path.join(dir, 'status.json'), JSON.stringify(status, null, 2));
}
