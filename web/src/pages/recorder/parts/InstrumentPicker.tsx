import { NativeSelect } from '@chakra-ui/react';
import { recorder } from '../../../api/client';
import { useLoad } from '../../../lib/useLoad';

// InstrumentPicker picks the instrument when more than one has been
// recorded; with one (or none) it shows nothing.
export function InstrumentPicker({ value, onChange }: { value: string; onChange(v: string): void }) {
  const { data } = useLoad((signal) => recorder.listInstruments({}, { signal }), [], 30_000, 'Could not list instruments');
  const all = data?.instruments ?? [];
  if (all.length < 2) return null;
  const options = all.includes(value) ? all : [value, ...all];
  return (
    <NativeSelect.Root size="sm" w="44">
      <NativeSelect.Field aria-label="Instrument" value={value} onChange={(e) => onChange(e.currentTarget.value)}>
        {options.map((i) => (
          <option key={i} value={i}>
            {i}
          </option>
        ))}
      </NativeSelect.Field>
      <NativeSelect.Indicator />
    </NativeSelect.Root>
  );
}
