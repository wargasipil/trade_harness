import { Box, chakra, Text } from '@chakra-ui/react';
import { candleBoxes, rangeOf, ticksOf, yOf } from '../../lib/chart';
import { fmtNumber, fmtPrice, fmtTime } from '../../lib/format';
import { useWidth } from '../../lib/useWidth';
import { ChartAxis } from './ChartAxis';

export interface CandlePoint {
  time?: Date;
  open: number;
  high: number;
  low: number;
  close: number;
}

const HEIGHT = 200;
const AXIS = 64; // px kept on the right for the price labels

// CandleChart draws candles (bid side) in plain SVG: green up, red down,
// price ticks on the right and the first/last time under it. Screen readers
// get the last close and the range as the picture's name.
export function CandleChart({ candles, label }: { candles: readonly CandlePoint[]; label: string }) {
  const { ref, width } = useWidth<HTMLDivElement>();
  const plot = Math.max(50, width - AXIS);
  const boxes = candleBoxes(candles, plot, HEIGHT);
  const r = rangeOf(candles.flatMap((c) => [c.high, c.low]));
  const last = candles[candles.length - 1];
  const name = last ? `${label}: last close ${fmtPrice(last.close)}, ${candles.length} candles` : label;
  return (
    <Box ref={ref} w="full">
      <svg width={width} height={HEIGHT} role="img" aria-label={name}>
        {r && <ChartAxis ticks={ticksOf(r, 4)} y={(v) => yOf(v, r, HEIGHT)} width={plot} height={HEIGHT} format={(v) => fmtNumber(v, 2)} />}
        {boxes.map((b, i) => (
          <g key={i}>
            <chakra.line x1={b.x} x2={b.x} y1={b.wickTop} y2={b.wickBottom} stroke={b.up ? 'green.solid' : 'red.solid'} strokeWidth={1} />
            <chakra.rect
              x={b.x - b.width / 2}
              y={b.bodyTop}
              width={b.width}
              height={b.bodyHeight}
              fill={b.up ? 'green.solid' : 'red.solid'}
            />
          </g>
        ))}
      </svg>
      <Box display="flex" justifyContent="space-between" w={`${plot}px`} mt="1">
        <Text fontSize="xs" color="ink.muted">
          {fmtTime(candles[0]?.time)}
        </Text>
        <Text fontSize="xs" color="ink.muted">
          {fmtTime(last?.time)}
        </Text>
      </Box>
    </Box>
  );
}
