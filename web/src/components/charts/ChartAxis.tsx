import { chakra } from '@chakra-ui/react';

export interface ChartAxisProps {
  ticks: readonly number[];
  y(v: number): number;
  // width is the plot's width; the labels sit right of it.
  width: number;
  height: number;
  format(v: number): string;
}

// ChartAxis draws faint horizontal gridlines with their values on the right.
export function ChartAxis({ ticks, y, width, height, format }: ChartAxisProps) {
  return (
    <g aria-hidden>
      {ticks.map((t) => (
        <g key={t}>
          <chakra.line x1={0} x2={width} y1={y(t)} y2={y(t)} stroke="border" strokeWidth={1} strokeDasharray="3 3" />
          <chakra.text
            x={width + 6}
            y={Math.min(Math.max(y(t) + 4, 11), height - 2)}
            fontSize="11px"
            fill="ink.muted"
            style={{ fontVariantNumeric: 'tabular-nums' }}
          >
            {format(t)}
          </chakra.text>
        </g>
      ))}
    </g>
  );
}
