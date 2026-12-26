// A runes module (not a component): a plain externally-driven $state object
// plus the real WorkSteps mount. Runes in .svelte.ts are the Svelte 5 way
// to share reactive state with a test; no component exports to chase.
import { mount, unmount } from 'svelte';
import WorkSteps from '../../src/features/chat-stream/WorkSteps.svelte';
import type { ChatMessage } from '../../src/shared/api/client';
import type { ContextUsage } from '../../src/features/chat-stream/context-meter';

export const rows: ChatMessage[] = [
  { id: 'turn-1', session_id: 's', execution_id: 'exec-root', role: 'user', content: 'fact-check three claims', created_at: '2026-12-01T15:00:00Z', seq: 1 } as unknown as ChatMessage,
  { id: 'm-root-1', session_id: 's', execution_id: 'exec-root', role: 'assistant', agent: 'root', content: '', reasoning: 'Delegating the first claim to a researcher.', tool_calls: JSON.stringify([{ id: 'c1', type: 'function', function: { name: 'delegate_research-agent', arguments: JSON.stringify({ task: 'child-task verify the 2014 fiscal claim against RBI and budget documents' }) } }]), created_at: '2026-12-01T15:00:05Z', seq: 2 } as unknown as ChatMessage,
  { id: 'm-child-1', session_id: 's', execution_id: 'exec-c1', role: 'assistant', agent: 'research-agent', content: '', reasoning: 'Reading the ward spec first.', tool_calls: JSON.stringify([{ id: 'k1', type: 'function', function: { name: 'read', arguments: JSON.stringify({ path: 'spec.md' }) } }]), created_at: '2026-12-01T15:00:09Z', seq: 3 } as unknown as ChatMessage,
];

/** Externally driven: the test assigns .usage and WorkSteps re-renders. */
export const drive = $state<{ usage: ReadonlyMap<string, ContextUsage> }>({ usage: new Map() });

/** Mount the REAL WorkSteps into `host`, bound to the driven usage map. */
export function mountWorkStepsFixture(host: HTMLElement) {
  const app = mount(WorkSteps, {
    target: host,
    props: {
      messages: rows,
      liveTurnId: 'm-child-1', // a subagent mid-turn: its delegation is the live unit of work
      get usage() { return drive.usage; },
    },
  });
  return {
    setUsage(next: Map<string, ContextUsage>) { drive.usage = next; },
    dispose() { unmount(app); },
  };
}
