import { HStack, List, Text } from '@chakra-ui/react';
import { StatusBadge } from '@wargasipil/san-ui-kit';
import { Section } from '../../../components/Section';
import type { KillEvent } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtDateTime, toDate } from '../../../lib/format';
import { byLabel } from '../../../lib/risk';

// KillLog lists the newest trips and resets (kill_log.jsonl), newest first.
export function KillLog({ events }: { events: KillEvent[] }) {
  return (
    <Section title="Kill switch log" hint="Every trip and reset, newest first.">
      {events.length === 0 ? (
        <Text color="ink.muted" fontSize="sm">
          The kill switch has never been tripped.
        </Text>
      ) : (
        <List.Root variant="plain" gap="0">
          {events.map((e, i) => (
            <List.Item key={i} py="2" borderTopWidth={i === 0 ? '0' : '1px'} borderColor="border">
              <HStack gap="3" w="full" align="flex-start">
                <StatusBadge status={e.event === 'trip' ? 'failed' : 'passed'} label={e.event} size="sm" />
                <Text flex="1" fontSize="sm" color="ink" wordBreak="break-word">
                  {e.reason || '—'}
                  <Text as="span" color="ink.muted">
                    {' '}
                    · by {byLabel(e.by)}
                  </Text>
                </Text>
                <Text fontSize="xs" color="ink.muted" whiteSpace="nowrap">
                  {fmtDateTime(toDate(e.time))}
                </Text>
              </HStack>
            </List.Item>
          ))}
        </List.Root>
      )}
    </Section>
  );
}
