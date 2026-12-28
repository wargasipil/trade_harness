import { Box, chakra, HStack, Text } from '@chakra-ui/react';
import { linePath, rangeOf, ticksOf, yOf } from '../../lib/chart';
import { fmtDateTime, fmtNumber } from '../../lib/format';
import { useWidth } from '../../lib/useWidth';
import { ChartAxis } from './ChartAxis';

export interface LineSeries {
  name: string;
  values: readonly number[];
  // color is a token: chart.1, chart.2, ...
  color: string;
  dashed?: boolean;
}

const HEIGHT = 220;
const AXIS = 72;

// LineChart draws one or more series over the same points (equity and
// balance) in plain SVG with the kit's chart colours, a value axis on the
// right, the first/last time under it and a legend. Screen readers get the
// first and last value of each series as the picture's name.
export function LineChart({ series, times, label }: { series: readonly LineSeries[]; times: readonly (Date | undefined)[]; label: string }) {
  const { ref, width } = useWidth<HTMLDivElement>();
  const plot = Math.max(50, width - AXIS);
  const r = rangeOf(series.flatMap((s) => s.values));
  const summary = series
    .filter((s) => s.values.length > 0)
    .map((s) => `${s.name} ${fmtNumber(s.values[0])} to ${fmtNumber(s.values[s.values.length - 1])}`)
    .join('; ');
  return (
    <Box ref={ref} w="full">
      <HStack gap="4" mb="2" wrap="wrap">
        {series.map((s) => (
          <HStack key={s.name} gap="1.5">
            <Box w="4" h="0.5" bg={s.color} />
            <Text fontSize="xs" color="ink.muted">
              {s.name}
            </Text>
          </HStack>
        ))}
      </HStack>
      <svg width={width} height={HEIGHT} role="img" aria-label={`${label}: ${summary}`}>
        {r && <ChartAxis ticks={ticksOf(r, 4)} y={(v) => yOf(v, r, HEIGHT)} width={plot} height={HEIGHT} format={(v) => fmtNumber(v)} />}
        {series.map((s) => (
          <chakra.path
            key={s.name}
            d={linePath(s.values, plot, HEIGHT, r)}
            fill="none"
            stroke={s.color}
            strokeWidth={2}
            strokeDasharray={s.dashed ? '5 4' : undefined}
            strokeLinejoin="round"
          />
        ))}
      </svg>
      <Box display="flex" justifyContent="space-between" w={`${plot}px`} mt="1">
        <Text fontSize="xs" color="ink.muted">
          {fmtDateTime(times[0])}
        </Text>
        <Text fontSize="xs" color="ink.muted">
          {fmtDateTime(times[times.length - 1])}
        </Text>
      </Box>
    </Box>
  );
}
