// End-to-end check of the web UI in headless Chrome, with screenshots.
//
// It makes a throwaway data dir with the real CLI wherever one exists:
//   sim new + sim replay (candle account A, from a generated M15 CSV),
//   sim new --mode tick (account T), risk check (allowed and refused
//   decisions, against hand-written permission files: no CLI writes those),
//   chat -p (one real Claude Code call, skipped with E2E_CHAT=0),
// and writes the recorder's files by hand (the recorder needs live Exness
// keys). Then it starts `trade_harness serve` on 127.0.0.1, opens every page,
// trips the kill switch through the UI's dialog (the only write the UI has),
// checks what each page shows and saves the screenshots.
//
//   bash ../build.sh               # bin/trade_harness(.exe) with the app embedded
//   npm run e2e                    # from web/
//
// Env: TH_EXE (binary, default ../bin/trade_harness[.exe]), CHROME (browser,
// default the installed Chrome or Playwright's Chromium), SHOTS (screenshot
// folder, default <tmp>/trade_harness_shots), E2E_CHAT=0 (no Claude call),
// KEEP=1 (keep the data dir). Each run uses a fresh browser profile.
import { spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';
import { seedRecorder } from './recorder_fixture.mjs';
import { seedRisk, seedRiskState, seedSim } from './seed.mjs';

const here = path.dirname(fileURLToPath(import.meta.url));
const win = process.platform === 'win32';
const EXE = process.env.TH_EXE ?? path.resolve(here, '../../bin/trade_harness' + (win ? '.exe' : ''));
const SHOTS = process.env.SHOTS ?? path.join(os.tmpdir(), 'trade_harness_shots');
const DATA = fs.mkdtempSync(path.join(os.tmpdir(), 'th_e2e-'));
const EMPTY = fs.mkdtempSync(path.join(os.tmpdir(), 'th_e2e_empty-'));
const PORT = 7597;
const BASE = `http://127.0.0.1:${PORT}`;
const EMPTY_BASE = `http://127.0.0.1:${PORT + 1}`;
fs.mkdirSync(SHOTS, { recursive: true });

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const failures = [];
const check = (ok, what) => {
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${what}`);
  if (!ok) failures.push(what);
};

// cli runs the real binary on the data dir and returns its output.
export function cli(args, { allowFail = false, input } = {}) {
  const r = spawnSync(EXE, ['--data', DATA, ...args], { encoding: 'utf8', input, timeout: 300_000 });
  const out = `${r.stdout ?? ''}${r.stderr ?? ''}`.trim();
  if (r.status !== 0 && !allowFail) throw new Error(`trade_harness ${args.join(' ')} failed (${r.status}):\n${out}`);
  return { status: r.status, out };
}

function findChrome() {
  if (process.env.CHROME) return process.env.CHROME;
  if (!win) return undefined;
  for (const p of ['C:/Program Files/Google/Chrome/Application/chrome.exe', 'C:/Program Files (x86)/Google/Chrome/Application/chrome.exe']) {
    if (fs.existsSync(p)) return p;
  }
  return undefined;
}

function serve(data, port) {
  const p = spawn(EXE, ['--data', data, 'serve', '--addr', `127.0.0.1:${port}`, '--port-tries', '0'], { stdio: ['ignore', 'pipe', 'pipe'] });
  p.stdout.on('data', (b) => process.stdout.write(`[serve ${port}] ${b}`));
  p.stderr.on('data', (b) => process.stdout.write(`[serve ${port}] ${b}`));
  return p;
}

async function waitUp(base) {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(base + '/')).ok) return;
    } catch {}
    await sleep(100);
  }
  throw new Error(`${base} did not come up`);
}

async function shot(page, name) {
  await sleep(400);
  const file = path.join(SHOTS, `${name}.png`);
  await page.screenshot({ path: file, fullPage: true });
  console.log(`     shot ${file}`);
  return file;
}

async function main() {
  if (!fs.existsSync(EXE)) throw new Error(`no binary at ${EXE}; run build.sh first (or set TH_EXE)`);
  console.log(`data ${DATA}\nshots ${SHOTS}`);
  const servers = [];
  try {
    // Data, through the real CLI where one exists.
    seedSim(cli, DATA);
    seedRisk(cli, DATA);
    seedRiskState(DATA);
    let sessionId = '';
    if (process.env.E2E_CHAT !== '0') {
      const r = cli(['chat', '-p', 'What time is it in WIB right now? Use the clock tool.', '--max-calls-per-day', '20'], { allowFail: true });
      console.log(`chat: ${r.status === 0 ? 'ok' : 'failed'}: ${r.out.slice(0, 300)}`);
    }
    const sessDir = path.join(DATA, 'sessions');
    if (fs.existsSync(sessDir)) sessionId = (fs.readdirSync(sessDir).find((f) => f.endsWith('.jsonl')) ?? '').replace(/\.jsonl$/, '');
    seedRecorder(DATA, new Date());

    servers.push(serve(DATA, PORT), serve(EMPTY, PORT + 1));
    await waitUp(BASE);
    await waitUp(EMPTY_BASE);
    const browser = await chromium.launch({ executablePath: findChrome(), headless: true });
    try {
      await run(browser, sessionId, () => servers[0].kill());
    } finally {
      await browser.close();
    }
  } finally {
    for (const s of servers) s.kill();
    if (process.env.KEEP !== '1') {
      await sleep(300); // let the servers let go of their files (Windows)
      fs.rmSync(DATA, { recursive: true, force: true });
      fs.rmSync(EMPTY, { recursive: true, force: true });
    }
  }
  console.log(failures.length ? `\n${failures.length} FAILED:\n- ${failures.join('\n- ')}` : '\nall checks passed');
  process.exit(failures.length ? 1 : 0);
}

async function run(browser, sessionId, stopMain) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'light' });
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(String(e)));
  page.on('console', (m) => m.type() === 'error' && errors.push(m.text()));
  const text = () => page.locator('body').innerText();

  // Recorder
  seedRecorder(DATA, new Date()); // status.json fresh (not stale)
  await page.goto(`${BASE}/recorder`);
  await page.getByTestId('connection-card').waitFor();
  await page.waitForSelector('svg[aria-label^="XAUUSDm M1"]');
  const rec = await text();
  check(/Connected/.test(rec), 'recorder: connected badge');
  check(/Ticks today/.test(rec) && /Gaps today/.test(rec), 'recorder: counters');
  check(/no_ticks|disconnected/.test(rec), 'recorder: gaps table has rows');
  check(/token refresh failed/.test(rec), 'recorder: last error');
  await shot(page, '01_recorder_1440');

  // Sim accounts
  await page.goto(`${BASE}/sim`);
  await page.getByRole('row', { name: /^A\b/ }).first().waitFor();
  const sims = await text();
  check(/candle/.test(sims) && /tick/.test(sims), 'sim: both accounts listed');
  await shot(page, '02_sim_accounts_1440');
  await page.getByRole('row', { name: /^A\b/ }).first().click();
  await page.waitForURL(/\/sim\/A$/);
  await page.waitForSelector('svg[aria-label^="Equity curve"]');
  const acc = await text();
  check(/Account A/.test(acc) && /Trades/.test(acc), 'sim: account A detail');
  check(/moving_average/.test(acc), 'sim: replay listed');
  await shot(page, '03_sim_account_A_1440');
  await page.goto(`${BASE}/sim/T`);
  await page.getByText('Account T').first().waitFor();
  await shot(page, '04_sim_account_T_1440');

  // Risk: armed, the trip dialog, then tripped through the UI
  await page.goto(`${BASE}/risk`);
  await page.getByTestId('kill-armed').waitFor();
  await page.getByText('Max daily loss').first().waitFor();
  await page.getByRole('radio', { name: /Refused/ }).waitFor();
  check(/allowed/.test(await text()) && /refused/.test(await text()), 'risk: decisions allowed and refused');
  await page.getByTestId('day-loss').waitFor();
  check(/11\.60 of 30\.00/.test(await page.getByTestId('day-loss').innerText()), 'risk: today loss against the max');
  await shot(page, '05_risk_armed_1440');
  await page.getByRole('radio', { name: /Refused/ }).click();
  await sleep(800);
  check(!/\ballowed\b\s*\n/.test(await page.locator('table').last().innerText()), 'risk: refused filter shows no allowed rows');
  await shot(page, '06_risk_refused_filter_1440');
  await page.getByTestId('trip-button').click();
  await page.getByTestId('trip-reason').waitFor();
  await page.getByRole('button', { name: 'Trip kill switch' }).last().click();
  await page.getByText('Say why you stop trading').waitFor();
  check(true, 'risk: empty reason refused in the dialog');
  await page.getByTestId('trip-reason').fill('e2e: spike on NFP, feed looks wrong');
  await shot(page, '07_risk_trip_dialog_1440');
  await page.getByRole('button', { name: 'Trip kill switch' }).last().click();
  await page.getByTestId('kill-banner').waitFor({ timeout: 10_000 });
  check(/KILL SWITCH TRIPPED/.test(await text()), 'risk: banner after trip');
  const kill = JSON.parse(fs.readFileSync(path.join(DATA, 'risk', 'kill.json'), 'utf8'));
  check(kill.tripped === true && kill.by === 'ui', 'risk: kill.json tripped by ui');
  // A check after the trip is refused by the kill switch (real CLI).
  const after = cli(['risk', 'check', '--file', path.join(DATA, 'proposal_ok.json')], { allowFail: true });
  check(after.status !== 0 && /kill/.test(after.out), 'risk: entry refused after the trip');
  await page.waitForSelector('text=KILL', { timeout: 5000 });
  await page.reload();
  await page.getByTestId('kill-banner').waitFor();
  await sleep(1500);
  await shot(page, '08_risk_tripped_1440');

  // Agent
  await page.goto(`${BASE}/agent`);
  await page.getByTestId('calls-today').waitFor();
  await sleep(800);
  await shot(page, '09_agent_sessions_1440');
  if (sessionId) {
    await page.goto(`${BASE}/agent/${encodeURIComponent(sessionId)}`);
    await page.getByTestId('transcript').waitFor();
    const tr = await text();
    check(/You/.test(tr) && /(Answer|Error)/.test(tr), 'agent: transcript has the question and an end');
    check(/Tool call clock|Tool result clock/.test(tr), 'agent: transcript shows the tool call');
    await shot(page, '10_agent_session_1440');
  } else {
    check(process.env.E2E_CHAT === '0', 'agent: a chat session exists');
  }

  // 1024 wide (sidebar collapses to icons there) and dark mode
  await page.setViewportSize({ width: 1024, height: 768 });
  await page.goto(`${BASE}/risk`);
  await page.getByTestId('kill-banner').waitFor();
  await shot(page, '11_risk_1024');
  seedRecorder(DATA, new Date());
  await page.goto(`${BASE}/recorder`);
  await page.getByTestId('connection-card').waitFor();
  await shot(page, '12_recorder_1024');
  const dark = await browser.newContext({ viewport: { width: 1440, height: 900 }, colorScheme: 'dark' });
  const dp = await dark.newPage();
  await dp.goto(`${BASE}/sim/A`);
  await dp.waitForSelector('svg[aria-label^="Equity curve"]');
  await shot(dp, '13_sim_account_A_dark_1440');
  await dark.close();

  // Empty data dir: the empty states say what to run.
  await page.setViewportSize({ width: 1440, height: 900 });
  for (const [p, want, name] of [
    ['/recorder', /No recording yet/, '14_empty_recorder'],
    ['/sim', /No simulated accounts yet/, '15_empty_sim'],
    ['/risk', /No decisions yet/, '16_empty_risk'],
    ['/agent', /No sessions yet/, '17_empty_agent'],
  ]) {
    await page.goto(EMPTY_BASE + p);
    await page.getByText(want).first().waitFor({ timeout: 10_000 });
    check(true, `empty: ${p}`);
    await shot(page, name);
  }

  // The server going away shows the offline bar (the app keeps reconnecting).
  await page.goto(`${BASE}/sim`);
  await page.getByRole('row', { name: /^A\b/ }).first().waitFor();
  stopMain();
  await page.getByText('No answer from trade_harness serve').waitFor({ timeout: 15_000 });
  check(true, 'offline bar after the server stopped');
  await shot(page, '18_offline_1440');

  check(errors.filter((e) => !/Failed to load resource|ERR_CONNECTION_REFUSED|Failed to fetch/.test(e)).length === 0, `no page errors (${errors.join(' | ')})`);
  await ctx.close();
}

main().catch((e) => {
  console.error(e);
  process.exit(1);
});
