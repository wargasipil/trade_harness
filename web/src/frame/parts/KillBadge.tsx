import { Badge } from '@chakra-ui/react';

// KillBadge marks the Risk menu item while the kill switch is tripped.
export function KillBadge() {
  return (
    <Badge colorPalette="red" variant="solid" size="sm" aria-label="Kill switch tripped">
      KILL
    </Badge>
  );
}
