import { Link } from '@chakra-ui/react';
import type { ReactNode } from 'react';
import { linkProps } from '../lib/useRoute';

// AppLink is a link to another page of the app (no reload).
export function AppLink({ href, children }: { href: string; children: ReactNode }) {
  return (
    <Link colorPalette="brand" color="colorPalette.fg" {...linkProps(href)}>
      {children}
    </Link>
  );
}
