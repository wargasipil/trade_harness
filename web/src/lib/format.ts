// Formatting helpers shared by every page. Pure functions (no React), so
// node --test runs them (format.test.ts).

// TimestampLike is google.protobuf.Timestamp as protobuf-es gives it.
export interface TimestampLike {
  seconds: bigint;
  nanos: number;
}

// toDate turns a Timestamp into a Date; a missing or zero one is undefined
// (proto3 leaves unset times out).
export function toDate(ts: TimestampLike | undefined): Date | undefined {
  if (!ts) return undefined;
  const ms = Number(ts.seconds) * 1000 + Math.floor(ts.nanos / 1e6);
  // Go's zero time (0001-01-01) and the Unix epoch both mean "not set".
  if (ms <= 0) return undefined;
  return new Date(ms);
}

const DASH = '—';

// fmtNumber shows a number with grouping and a fixed number of decimals.
export function fmtNumber(n: number | undefined, digits = 2): string {
  if (n === undefined || !Number.isFinite(n)) return DASH;
  return n.toLocaleString('en-US', { minimumFractionDigits: digits, maximumFractionDigits: digits });
}

// fmtPrice shows a quote price: 2 decimals from 100 up (XAUUSD; sim fills
// with slippage carry more, which is noise there), up to 5 below 100 (FX).
export function fmtPrice(n: number | undefined): string {
  if (n === undefined || !Number.isFinite(n) || n === 0) return DASH;
  const decimals = Math.abs(n) >= 100 ? 2 : Math.min(5, Math.max(2, decimalsOf(n)));
  return fmtNumber(n, decimals);
}

function decimalsOf(n: number): number {
  const s = String(n);
  const dot = s.indexOf('.');
  return dot < 0 || s.includes('e') ? 0 : s.length - dot - 1;
}

// fmtMoney shows an amount with its currency: "1,234.50 USD".
export function fmtMoney(n: number | undefined, currency = ''): string {
  const v = fmtNumber(n, 2);
  return currency && v !== DASH ? `${v} ${currency}` : v;
}

// fmtSigned shows a profit or loss with its sign: "+12.30", "−4.00", "0.00".
export function fmtSigned(n: number | undefined, digits = 2): string {
  if (n === undefined || !Number.isFinite(n)) return DASH;
  const v = fmtNumber(Math.abs(n), digits);
  if (Math.abs(n) < 0.5 * 10 ** -digits) return fmtNumber(0, digits);
  return n > 0 ? `+${v}` : `−${v}`;
}

// trendOf is the colour direction of a profit: up (green), down (red) or flat.
export function trendOf(n: number | undefined): 'up' | 'down' | 'flat' {
  if (n === undefined || !Number.isFinite(n) || Math.abs(n) < 0.005) return 'flat';
  return n > 0 ? 'up' : 'down';
}

// fmtAge shows a duration in the largest two units: "4 s", "2 min 5 s",
// "3 h 12 min", "2 d 4 h". Negative or missing: "—".
export function fmtAge(ms: number | bigint | undefined): string {
  if (ms === undefined) return DASH;
  let s = Math.floor(Number(ms) / 1000);
  if (!Number.isFinite(s) || s < 0) return DASH;
  if (s < 60) return `${s} s`;
  const units: [number, string][] = [
    [86400, 'd'],
    [3600, 'h'],
    [60, 'min'],
    [1, 's'],
  ];
  const out: string[] = [];
  for (const [size, name] of units) {
    if (s >= size || out.length > 0) {
      const v = Math.floor(s / size);
      s -= v * size;
      if (out.length > 0 && v === 0) break;
      out.push(`${v} ${name}`);
      if (out.length === 2) break;
    }
  }
  return out.join(' ');
}

// fmtMs shows a short duration such as a model call: "850 ms", "12.4 s".
export function fmtMs(ms: number | bigint | undefined): string {
  if (ms === undefined) return DASH;
  const n = Number(ms);
  if (!Number.isFinite(n) || n < 0) return DASH;
  if (n < 1000) return `${Math.round(n)} ms`;
  if (n < 60_000) return `${(n / 1000).toFixed(1)} s`;
  return fmtAge(n);
}

// fmtDateTime shows a time as "28 Dec 2026, 14:03:05" in the browser's time
// zone (timeZone for tests).
export function fmtDateTime(d: Date | undefined, timeZone?: string): string {
  if (!d) return DASH;
  return d.toLocaleString('en-GB', {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
    timeZone,
  });
}

// fmtTime shows only the clock: "14:03:05".
export function fmtTime(d: Date | undefined, timeZone?: string): string {
  if (!d) return DASH;
  return d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false, timeZone });
}

// fmtCount shows an integer with grouping: "12,400".
export function fmtCount(n: number | bigint | undefined): string {
  if (n === undefined) return DASH;
  return Number(n).toLocaleString('en-US');
}

// fmtUsd shows a model cost: "$0.0123".
export function fmtUsd(n: number | undefined): string {
  if (n === undefined || !Number.isFinite(n)) return DASH;
  return `$${n.toFixed(n !== 0 && Math.abs(n) < 1 ? 4 : 2)}`;
}
