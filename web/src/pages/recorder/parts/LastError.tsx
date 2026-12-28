import { Alert, Text } from '@chakra-ui/react';
import { Section } from '../../../components/Section';
import type { RecorderStatus } from '../../../gen/trade_harness/v1/recorder_pb';
import { fmtDateTime, toDate } from '../../../lib/format';

// LastError shows the recorder's last error (status.json's last_error) with
// its time, or says there was none.
export function LastError({ status }: { status?: RecorderStatus }) {
  const err = status?.lastError ?? '';
  return (
    <Section title="Last error">
      {err ? (
        <Alert.Root status="warning" data-testid="last-error">
          <Alert.Indicator />
          <Alert.Content>
            <Alert.Title>{fmtDateTime(toDate(status?.lastErrorAt))}</Alert.Title>
            <Alert.Description wordBreak="break-word">{err}</Alert.Description>
          </Alert.Content>
        </Alert.Root>
      ) : (
        <Text color="ink.muted" fontSize="sm">
          No error since the recorder started.
        </Text>
      )}
    </Section>
  );
}
