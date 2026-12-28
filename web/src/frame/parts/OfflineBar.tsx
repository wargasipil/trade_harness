import { Alert, Code } from '@chakra-ui/react';
import { fmtAge } from '../../lib/format';
import { useNow } from '../../lib/useNow';
import { useLiveStatus } from '../../status/context';

// OfflineBar shows across the top of every page while the status stream is
// down (the server was stopped or restarted). The app keeps reconnecting by
// itself; the numbers on the pages are as of the last good read.
export function OfflineBar() {
  const { online, since } = useLiveStatus();
  const now = useNow(1000);
  if (online) return null;
  const down = since ? Math.max(0, now - since.getTime()) : 0;
  return (
    <Alert.Root status="error" variant="solid" mb="4" role="alert" data-testid="offline-bar">
      <Alert.Indicator />
      <Alert.Content>
        <Alert.Title>No answer from trade_harness serve</Alert.Title>
        <Alert.Description>
          Offline for {fmtAge(down)}; reconnecting every 2 s. If you stopped it, start it again with{' '}
          <Code colorPalette="red" variant="solid" bg="red.emphasized">
            trade_harness serve
          </Code>
          . The numbers below are from the last good read.
        </Alert.Description>
      </Alert.Content>
    </Alert.Root>
  );
}
