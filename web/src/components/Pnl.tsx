import { Text } from '@chakra-ui/react';
import { fmtSigned, trendOf } from '../lib/format';

// Pnl shows a profit or loss with its sign, green when up and red when
// down (the kit's money rule), in tabular figures.
export function Pnl({ value, digits = 2 }: { value: number | undefined; digits?: number }) {
  const t = trendOf(value);
  const color = t === 'up' ? 'green.fg' : t === 'down' ? 'red.fg' : 'ink';
  return (
    <Text as="span" color={color} fontVariantNumeric="tabular-nums" whiteSpace="nowrap">
      {fmtSigned(value, digits)}
    </Text>
  );
}
