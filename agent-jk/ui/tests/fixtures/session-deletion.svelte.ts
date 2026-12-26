import { createSessions, type Sessions } from '../../src/entities/session/session.svelte';

/** Start the real session store in an effect owner for browser tests. */
export function sessionDeletionFixture() {
  let state!: Sessions;
  const dispose = $effect.root(() => { state = createSessions(); });
  return { state, dispose };
}
