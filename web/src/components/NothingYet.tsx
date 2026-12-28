import { Code } from '@chakra-ui/react';
import { EmptyState } from '@wargasipil/san-ui-kit';
import type { ReactNode } from 'react';

export interface NothingYetProps {
  icon: ReactNode;
  title: string;
  // command is what to run to fill the page ("trade_harness record").
  command?: string;
  children?: ReactNode;
  size?: 'sm' | 'md' | 'lg';
}

// NothingYet is the empty state of a page or table: what is missing and the
// command that fills it (the UI is read-only, so the action is a command).
export function NothingYet({ icon, title, command, children, size = 'md' }: NothingYetProps) {
  return (
    <EmptyState.Root size={size}>
      <EmptyState.Indicator>{icon}</EmptyState.Indicator>
      <EmptyState.Title>{title}</EmptyState.Title>
      <EmptyState.Description>
        {children}
        {command && (
          <>
            {children ? ' ' : ''}Run <Code>{command}</Code>.
          </>
        )}
      </EmptyState.Description>
    </EmptyState.Root>
  );
}
