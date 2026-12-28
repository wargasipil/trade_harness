import { Field, Text, Textarea } from '@chakra-ui/react';
import { FormDialog, notify } from '@wargasipil/san-ui-kit';
import { useState } from 'react';
import { risk } from '../../../api/client';
import { REASON_MAX, reasonProblem } from '../../../lib/risk';

export interface TripDialogProps {
  open: boolean;
  onOpenChange(open: boolean): void;
  // onTripped runs after the server tripped the switch.
  onTripped(): void;
}

// TripDialog asks for the reason before tripping the kill switch (the one
// write the UI has). The reason is kept in kill.json and kill_log.jsonl.
// Tripping stops new entries only; it never closes positions, and only
// `trade_harness risk reset` clears it.
export function TripDialog({ open, onOpenChange, onTripped }: TripDialogProps) {
  const [problem, setProblem] = useState('');
  return (
    <FormDialog
      open={open}
      onOpenChange={({ open }) => {
        setProblem('');
        onOpenChange(open);
      }}
      title="Trip the kill switch?"
      description="Every new entry is refused until someone runs trade_harness risk reset on this machine. Open positions stay as they are."
      saveLabel="Trip kill switch"
      failedTitle="Could not trip the kill switch"
      onSubmit={async ({ data }) => {
        const reason = String(data.get('reason') ?? '');
        const p = reasonProblem(reason);
        setProblem(p);
        if (p) return false;
        const res = await risk.tripKillSwitch({ reason: reason.trim() });
        notify(
          res.alreadyTripped ? 'Kill switch was already tripped' : 'Kill switch tripped',
          res.alreadyTripped ? 'info' : 'success',
          res.alreadyTripped ? 'Its first reason is kept; this trip was logged.' : 'New entries are refused from now on.',
        );
        onTripped();
      }}
    >
      <Field.Root required invalid={problem !== ''}>
        <Field.Label>Reason</Field.Label>
        <Textarea
          name="reason"
          rows={3}
          maxLength={REASON_MAX + 20}
          placeholder="spike on NFP, feed looks wrong, ..."
          data-testid="trip-reason"
          onChange={() => problem && setProblem('')}
        />
        {problem ? <Field.ErrorText>{problem}</Field.ErrorText> : <Field.HelperText>Kept in the kill log with “by ui”.</Field.HelperText>}
      </Field.Root>
      <Text mt="3" fontSize="sm" color="ink.muted">
        Reset is CLI-only: <code>trade_harness risk reset --note "..."</code> (asks you to type RESET).
      </Text>
    </FormDialog>
  );
}
