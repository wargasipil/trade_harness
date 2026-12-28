import { CloseButton, Dialog, Portal } from '@chakra-ui/react';
import { CodeBlock } from '@wargasipil/san-ui-kit';
import type { Decision } from '../../../gen/trade_harness/v1/risk_pb';
import { fmtDateTime, toDate } from '../../../lib/format';
import { pretty } from '../../../lib/transcript';

// DecisionDialog shows one decision's whole line from decisions.jsonl
// (proposal, permission, quote) as JSON.
export function DecisionDialog({ decision, onClose }: { decision?: Decision; onClose(): void }) {
  return (
    <Dialog.Root open={!!decision} onOpenChange={({ open }) => !open && onClose()} size="lg">
      <Portal>
        <Dialog.Backdrop />
        <Dialog.Positioner>
          <Dialog.Content>
            <Dialog.Header>
              <Dialog.Title>
                {decision?.allowed ? 'Allowed' : 'Refused'} {decision?.kind} · {fmtDateTime(toDate(decision?.time))}
              </Dialog.Title>
            </Dialog.Header>
            <Dialog.Body>
              <CodeBlock code={pretty(decision?.json ?? '')} language="json" maxH="60vh" />
            </Dialog.Body>
            <Dialog.CloseTrigger asChild>
              <CloseButton size="sm" />
            </Dialog.CloseTrigger>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  );
}
