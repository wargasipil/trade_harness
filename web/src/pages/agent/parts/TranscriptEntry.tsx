import { Badge, Box, Flex, Stack, Text } from '@chakra-ui/react';
import { CodeBlock } from '@wargasipil/san-ui-kit';
import { AlertTriangleIcon, BotIcon, CheckCircle2Icon, UserIcon, WrenchIcon } from 'lucide-react';
import type { SessionEvent } from '../../../gen/trade_harness/v1/agent_pb';
import { fmtMs, fmtTime, fmtUsd, toDate } from '../../../lib/format';
import { type EntryKind, entryOf } from '../../../lib/transcript';

const look: Record<EntryKind, { palette: string; icon: typeof UserIcon }> = {
  user: { palette: 'brand', icon: UserIcon },
  model: { palette: 'gray', icon: BotIcon },
  tool_call: { palette: 'purple', icon: WrenchIcon },
  tool_result: { palette: 'purple', icon: WrenchIcon },
  final: { palette: 'green', icon: CheckCircle2Icon },
  error: { palette: 'red', icon: AlertTriangleIcon },
  other: { palette: 'gray', icon: BotIcon },
};

// TranscriptEntry is one event of a session: who (you, the model, a tool
// call or result, the answer, an error), when, the text and any JSON.
export function TranscriptEntry({ event }: { event: SessionEvent }) {
  const e = entryOf(event.kind, event.payloadJson);
  const { palette, icon: Icon } = look[e.isError ? 'error' : e.kind];
  const u = event.usage;
  const tool = e.kind === 'tool_call' || e.kind === 'tool_result';
  return (
    <Flex gap="3" align="flex-start" ps={tool ? { base: '4', md: '10' } : '0'} data-kind={e.kind}>
      <Box
        flexShrink={0}
        boxSize="8"
        rounded="full"
        bg={`${palette}.subtle`}
        color={`${palette}.fg`}
        display="flex"
        alignItems="center"
        justifyContent="center"
        aria-hidden
      >
        <Icon size={16} />
      </Box>
      <Stack gap="1.5" flex="1" minW="0">
        <Flex gap="2" align="center" wrap="wrap">
          <Text fontWeight="semibold" color="ink">
            {e.who}
          </Text>
          <Text fontSize="xs" color="ink.muted">
            {fmtTime(toDate(event.time))} · turn {event.turn}
          </Text>
          {u && u.calls > 0 && (
            <Badge variant="subtle" size="sm">
              {u.inputTokens.toString()} in / {u.outputTokens.toString()} out · {fmtMs(u.durationMs)} · {fmtUsd(u.costUsd)}
            </Badge>
          )}
        </Flex>
        {e.text && (
          <Box
            bg={e.kind === 'final' ? 'green.subtle' : e.isError ? 'red.subtle' : 'surface'}
            borderWidth="1px"
            borderColor="border"
            rounded="md"
            px="3"
            py="2"
            color="ink"
            whiteSpace="pre-wrap"
            wordBreak="break-word"
          >
            {e.text}
          </Box>
        )}
        {e.code && <CodeBlock code={e.code} language="json" maxH="20rem" size="sm" />}
      </Stack>
    </Flex>
  );
}
