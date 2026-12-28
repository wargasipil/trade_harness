// Seeds the e2e data dir through the real CLI: simulated accounts (sim new,
// sim replay from a generated M15 CSV) and risk decisions (risk check, with
// hand-written permission files because no CLI writes those).
import fs from 'node:fs';
import path from 'node:path';

const INST = 'XAUUSDm';

// m15CSV writes a san_backtest CSV (<inst>_M15.csv): a seeded random walk
// over the weekdays of November 2026, bid and ask (spread 0.2).
function m15CSV(dir) {
  fs.mkdirSync(dir, { recursive: true });
  let seed = 42;
  const rnd = () => ((seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648);
  const norm = () => Math.sqrt(-2 * Math.log(rnd() || 1e-9)) * Math.cos(2 * Math.PI * rnd());
  const rows = ['time,open,high,low,close,ask_open,ask_high,ask_low,ask_close,volume'];
  let px = 2650;
  const start = Date.UTC(2026, 10, 2);
  for (let k = 0; k < 29 * 96; k++) {
    const t = new Date(start + k * 15 * 60_000);
    if (t.getUTCDay() === 0 || t.getUTCDay() === 6) continue;
    const o = px;
    const c = o + norm() * 1.6 + 0.05;
    const hi = Math.max(o, c) + rnd() * 0.8;
    const lo = Math.min(o, c) - rnd() * 0.8;
    const f = (v) => v.toFixed(3);
    rows.push(`${t.toISOString().replace('.000Z', 'Z')},${f(o)},${f(hi)},${f(lo)},${f(c)},${f(o + 0.2)},${f(hi + 0.2)},${f(lo + 0.2)},${f(c + 0.2)},100`);
    px = c;
  }
  fs.writeFileSync(path.join(dir, `${INST}_M15.csv`), rows.join('\n') + '\n');
}

export function seedSim(cli, data) {
  const csv = path.join(data, 'e2e_csv');
  m15CSV(csv);
  cli(['sim', 'new', 'A', '--balance', '1000', '--note', 'A: candle replay (e2e)']);
  const r = cli(['sim', 'replay', 'A', '-p', 'moving_average', '--from', '2026-11-02', '--to', '2026-12-01', '--csv', csv]);
  console.log(`sim replay: ${r.out.split('\n').slice(-3).join(' | ')}`);
  cli(['sim', 'new', 'T', '--mode', 'tick', '--balance', '500', '--note', 'T: tick account (e2e)']);
}

// proposal writes a risk check file judged at `now` against a snapshot.
function proposal(file, now, p) {
  const q = { instrument: INST, time: now.toISOString(), bid: 2650, ask: 2650.2 };
  const body = {
    proposal: { track: 'm15', playbook: 'range_fade', instrument: INST, side: 'buy', ...p },
    now: now.toISOString(),
    account: { currency: 'USD', balance: 10000, equity: 10000 },
    quotes: [q],
    positions: [],
    orders: [],
    trades: [],
  };
  fs.writeFileSync(file, JSON.stringify(body, null, 2));
}

export function seedRisk(cli, data) {
  const now = new Date();
  const perm = path.join(data, 'permission');
  fs.mkdirSync(perm, { recursive: true });
  fs.writeFileSync(
    path.join(perm, 'menu.json'),
    JSON.stringify({
      regimes: ['trend_up', 'trend_down', 'range', 'unclear'],
      tracks: { m15: { range: ['range_fade'], trend_up: ['pullback_long'], trend_down: ['pullback_short'], unclear: [] } },
      max_validity: '2h',
    }),
  );
  fs.writeFileSync(
    path.join(perm, 'm15.json'),
    JSON.stringify({
      track: 'm15',
      regime: 'range',
      allowed: ['range_fade'],
      bias: 'both',
      size_mult: 1,
      valid_until: new Date(now.getTime() + 90 * 60_000).toISOString(),
      why: 'e2e: a range day',
      created_at: new Date(now.getTime() - 60_000).toISOString(),
      source: 'test',
    }),
  );
  const f = (name) => path.join(data, name);
  proposal(f('proposal_ok.json'), now, { sl: 2647 });
  proposal(f('proposal_nosl.json'), now, {});
  proposal(f('proposal_playbook.json'), now, { playbook: 'pullback_long', sl: 2647 });
  proposal(f('proposal_slside.json'), now, { sl: 2655 });
  const runs = [
    ['proposal_ok.json', true],
    ['proposal_nosl.json', false],
    ['proposal_ok.json', true],
    ['proposal_playbook.json', false],
    ['proposal_slside.json', false],
  ];
  for (const [file, ok] of runs) {
    const r = cli(['risk', 'check', '--file', f(file)], { allowFail: true });
    console.log(`risk check ${file}: ${r.out.split('\n')[0]}`);
    if ((r.status === 0) !== ok) throw new Error(`risk check ${file}: expected ${ok ? 'allowed' : 'refused'}: ${r.out}`);
  }
}

// seedRiskState writes risk/state.json as the engine does when it guards a
// running loop (dry runs never write it, and no loop exists yet): a day
// with some loss and a scalp session two losses in.
export function seedRiskState(data) {
  const now = new Date();
  const dayStart = new Date(now.getTime() - 7 * 3600_000);
  const session = new Date(now.getTime() - 50 * 60_000);
  const state = {
    updated: new Date(now.getTime() - 20_000).toISOString(),
    day: now.toISOString().slice(0, 10),
    day_start: dayStart.toISOString(),
    day_start_equity: 1000,
    equity: 988.4,
    day_loss: 11.6,
    max_daily_loss: 30,
    entries_today: 4,
    sessions: {
      scalp: { key: session.toISOString().slice(0, 16), start: session.toISOString(), trades: 3, consecutive_losses: 2, stopped: false },
    },
    kill: { tripped: false },
  };
  fs.writeFileSync(path.join(data, 'risk', 'state.json'), JSON.stringify(state, null, 2));
}
