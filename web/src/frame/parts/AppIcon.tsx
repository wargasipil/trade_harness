import { Box } from '@chakra-ui/react';

// AppIcon is trade_harness's own app icon: a dark rounded square with a
// white line drawing (a rising price line), as the kit's icon rule asks.
export function AppIcon() {
  return (
    <Box as="span" display="inline-flex" boxSize="7" rounded="md" bg="gray.900" color="white" alignItems="center" justifyContent="center">
      <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
        <path d="M3 17l6-7 4 3 8-8" />
      </svg>
    </Box>
  );
}
