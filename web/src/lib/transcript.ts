// Turns a session log's events (AgentService.GetSession) into readable
// transcript entries. The payloads are as the agent loop logs them
// (docs/agent.md):
//
//   user         {"text": "..."}
//   model        {"text"?, "tool_calls"?: [{id, name, args}], "structured"?}
//   tool_call    {"id", "name", "args"}
//   tool_result  {"id", "name", "content", "is_error"}
//   final        {"text", "structured"?}
//   error        {"error": "..."}

export type EntryKind = 'user' | 'model' | 'tool_call' | 'tool_result' | 'final' | 'error' | 'other';

export interface Entry {
  kind: EntryKind;
  // who is the label of the entry ("You", "Model", "Tool call clock.now").
  who: string;
  // text is the readable text (may be empty).
  text: string;
  // code is JSON shown in a code block (tool args, tool results,
  // structured output), pretty-printed; empty when there is none.
  code: string;
  // isError marks a failed tool result or an error event.
  isError: boolean;
}

const KINDS: readonly EntryKind[] = ['user', 'model', 'tool_call', 'tool_result', 'final', 'error'];

// pretty prints JSON with two spaces; text that is not JSON comes back as it is.
export function pretty(v: unknown): string {
  if (v === undefined || v === null) return '';
  if (typeof v === 'string') {
    try {
      return JSON.stringify(JSON.parse(v), null, 2);
    } catch {
      return v;
    }
  }
  return JSON.stringify(v, null, 2);
}

function parse(payloadJson: string): Record<string, unknown> {
  if (!payloadJson) return {};
  try {
    const v: unknown = JSON.parse(payloadJson);
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : { value: v };
  } catch {
    return { text: payloadJson };
  }
}

const str = (v: unknown): string => (typeof v === 'string' ? v : '');

// entryOf reads one event.
export function entryOf(kind: string, payloadJson: string): Entry {
  const p = parse(payloadJson);
  const k: EntryKind = (KINDS as readonly string[]).includes(kind) ? (kind as EntryKind) : 'other';
  switch (k) {
    case 'user':
      return { kind: k, who: 'You', text: str(p.text), code: '', isError: false };
    case 'model': {
      const calls = Array.isArray(p.tool_calls) ? (p.tool_calls as { name?: unknown }[]) : [];
      const names = calls.map((c) => str(c.name) || '?').join(', ');
      const text = str(p.text) || (calls.length > 0 ? `Asks for ${calls.length === 1 ? 'a tool' : 'tools'}: ${names}` : '');
      return { kind: k, who: 'Model', text, code: pretty(p.structured), isError: false };
    }
    case 'tool_call':
      return { kind: k, who: `Tool call ${str(p.name)}`.trim(), text: '', code: pretty(p.args), isError: false };
    case 'tool_result': {
      const isError = p.is_error === true;
      return {
        kind: k,
        who: `${isError ? 'Tool error' : 'Tool result'} ${str(p.name)}`.trim(),
        text: '',
        code: pretty(p.content),
        isError,
      };
    }
    case 'final':
      return { kind: k, who: 'Answer', text: str(p.text), code: pretty(p.structured), isError: false };
    case 'error':
      return { kind: k, who: 'Error', text: str(p.error) || pretty(p), code: '', isError: true };
    default:
      return { kind: 'other', who: kind || 'Event', text: '', code: pretty(payloadJson), isError: false };
  }
}

// usagePercent is calls against the daily cap, 0-100 (0 when there is no cap).
export function usagePercent(calls: number, max: number): number {
  if (max <= 0) return 0;
  return Math.min(100, Math.round((calls / max) * 100));
}
