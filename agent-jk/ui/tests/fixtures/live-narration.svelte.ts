// A runes module: externally-driven activity state + the real LiveNarration.
import { mount, unmount } from 'svelte';
import LiveNarration from '../../src/features/chat-stream/LiveNarration.svelte';
import { emptyLive, reduceLive, type LiveActivity } from '../../src/features/chat-stream/live-activity';

export const drive = $state<{ activity: LiveActivity }>({ activity: emptyLive() });

/** Apply one frame (the same reducer the panel uses) and re-render. */
export function push(ev: { id: string; kind: string; text?: string; executionId?: string; tool?: string; receivedAt?: number }) {
  drive.activity = reduceLive(drive.activity, ev);
}

export function resetLive() { drive.activity = emptyLive(); }

export function mountLiveNarrationFixture(host: HTMLElement) {
  const app = mount(LiveNarration, {
    target: host,
    props: { get activity() { return drive.activity; }, agentLabel: 'root' },
  });
  return { dispose() { unmount(app); } };
}
