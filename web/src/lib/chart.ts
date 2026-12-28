// Geometry for the two small SVG charts (the Recorder's M1 candles and a
// sim account's equity curve). Pure functions; the components only draw.

export interface Range {
  min: number;
  max: number;
}

// rangeOf is the min and max of the values, padded by pad (a share of the
// span) so the extremes do not touch the edges. A flat series gets a span
// of 1 around its value.
export function rangeOf(values: readonly number[], pad = 0.05): Range | undefined {
  const finite = values.filter((v) => Number.isFinite(v));
  if (finite.length === 0) return undefined;
  let min = Math.min(...finite);
  let max = Math.max(...finite);
  if (max - min < 1e-9) {
    min -= 0.5;
    max += 0.5;
  }
  const p = (max - min) * pad;
  return { min: min - p, max: max + p };
}

// yOf maps a value into [0, height], with max at the top (y = 0).
export function yOf(v: number, r: Range, height: number): number {
  return ((r.max - v) / (r.max - r.min)) * height;
}

export interface OHLCLike {
  open: number;
  high: number;
  low: number;
  close: number;
}

export interface CandleBox {
  // x is the centre of the candle; width its body width.
  x: number;
  width: number;
  bodyTop: number;
  bodyHeight: number;
  wickTop: number;
  wickBottom: number;
  up: boolean;
}

// candleBoxes lays the candles out across width x height, oldest on the
// left. The body is at least 1 px tall so a doji still shows.
export function candleBoxes(candles: readonly OHLCLike[], width: number, height: number): CandleBox[] {
  const r = rangeOf(candles.flatMap((c) => [c.high, c.low]));
  if (!r || candles.length === 0) return [];
  const slot = width / candles.length;
  const body = Math.max(1, Math.min(12, slot * 0.7));
  return candles.map((c, i) => {
    const top = yOf(Math.max(c.open, c.close), r, height);
    const bottom = yOf(Math.min(c.open, c.close), r, height);
    return {
      x: slot * i + slot / 2,
      width: body,
      bodyTop: top,
      bodyHeight: Math.max(1, bottom - top),
      wickTop: yOf(c.high, r, height),
      wickBottom: yOf(c.low, r, height),
      up: c.close >= c.open,
    };
  });
}

// linePath is an SVG path through the values, spread evenly across the
// width (the equity curve is thinned evenly by the server, so even spacing
// is close to time spacing). One value draws a flat line.
export function linePath(values: readonly number[], width: number, height: number, r = rangeOf(values)): string {
  if (!r || values.length === 0) return '';
  if (values.length === 1) {
    const y = yOf(values[0], r, height).toFixed(1);
    return `M0,${y}L${width},${y}`;
  }
  const step = width / (values.length - 1);
  return values.map((v, i) => `${i === 0 ? 'M' : 'L'}${(i * step).toFixed(1)},${yOf(v, r, height).toFixed(1)}`).join('');
}

// ticksOf gives n evenly spaced axis values over a range, top first.
export function ticksOf(r: Range, n = 4): number[] {
  if (n < 2) return [r.max];
  const step = (r.max - r.min) / (n - 1);
  return Array.from({ length: n }, (_, i) => r.max - step * i);
}
