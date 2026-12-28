import { Box, Button, Code, Flex, Heading, Stack, Text } from '@chakra-ui/react';
import { OctagonXIcon, ShieldCheckIcon } from 'lucide-react';
import type { KillSwitch } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtDateTime, toDate } from '../../../lib/format';
import { byLabel } from '../../../lib/risk';

export interface KillBannerProps {
  kill?: KillSwitch;
  onTrip(): void;
}

// KillBanner is the kill switch's state across the top of the Risk page.
// Tripped: a big solid red banner that cannot be missed, with the reason,
// who and when, and how to reset it (CLI only). Not tripped: a quiet card
// with the Trip kill switch button.
export function KillBanner({ kill, onTrip }: KillBannerProps) {
  if (kill?.tripped) {
    return (
      <Box bg="red.solid" color="red.contrast" rounded="lg" p={{ base: '4', md: '6' }} role="alert" data-testid="kill-banner">
        <Flex gap="4" align="flex-start">
          <Box as={OctagonXIcon} boxSize={{ base: '8', md: '12' }} flexShrink={0} aria-hidden />
          <Stack gap="1.5">
            <Heading as="h2" size={{ base: 'lg', md: '2xl' }}>
              KILL SWITCH TRIPPED: every new entry is refused
            </Heading>
            <Text fontSize="lg" fontWeight="medium">
              “{kill.reason}”
            </Text>
            <Text>
              Tripped by {byLabel(kill.by)} at {fmtDateTime(toDate(kill.at))}. Open positions are not closed by it.
            </Text>
            <Text>
              Reset is CLI-only, by a human:{' '}
              <Code colorPalette="red" variant="solid" bg="red.emphasized">
                trade_harness risk reset --note "why it is safe again"
              </Code>
            </Text>
          </Stack>
        </Flex>
      </Box>
    );
  }
  const reset = toDate(kill?.resetAt);
  return (
    <Flex
      bg="surface"
      borderWidth="1px"
      borderColor="border"
      rounded="lg"
      p="4"
      gap="4"
      align="center"
      wrap="wrap"
      data-testid="kill-armed"
    >
      <Box as={ShieldCheckIcon} boxSize="8" color="green.fg" aria-hidden />
      <Stack gap="0.5" flex="1" minW="60">
        <Heading as="h2" size="md" color="ink">
          Kill switch not tripped: entries allowed within the limits
        </Heading>
        <Text fontSize="sm" color="ink.muted">
          Tripping refuses every new entry at once; only <Code>trade_harness risk reset</Code> clears it.
          {reset ? ` Last reset ${fmtDateTime(reset)} by ${byLabel(kill?.resetBy ?? '')}${kill?.resetNote ? `: “${kill.resetNote}”` : ''}.` : ''}
        </Text>
      </Stack>
      <Button colorPalette="red" onClick={onTrip} data-testid="trip-button">
        <OctagonXIcon />
        Trip kill switch
      </Button>
    </Flex>
  );
}
