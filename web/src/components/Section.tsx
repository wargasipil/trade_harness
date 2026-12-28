import { Card, Flex, Heading, Text } from '@chakra-ui/react';
import type { ReactNode } from 'react';

export interface SectionProps extends Omit<Card.RootProps, 'title'> {
  title: string;
  hint?: ReactNode;
  // action sits at the right of the title (a filter, a link).
  action?: ReactNode;
}

// Section is one titled white card on a page (as in the kit's examples).
export function Section({ title, hint, action, children, ...rest }: SectionProps) {
  return (
    <Card.Root variant="outline" bg="surface" {...rest}>
      <Card.Header pb="0">
        <Flex gap="3" align="flex-start" justify="space-between" wrap="wrap">
          <div>
            <Heading as="h2" size="md" color="ink">
              {title}
            </Heading>
            {hint && (
              <Text fontSize="sm" color="ink.muted">
                {hint}
              </Text>
            )}
          </div>
          {action}
        </Flex>
      </Card.Header>
      <Card.Body>{children}</Card.Body>
    </Card.Root>
  );
}
