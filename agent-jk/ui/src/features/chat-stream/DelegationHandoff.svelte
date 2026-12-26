<script lang="ts">
  import type { components } from '../../shared/api/schema';

  type Handoff = components['schemas']['DelegationHandoff'];
  let { handoff }: { handoff: Handoff } = $props();

  const outcomes: Record<Handoff['outcome'], string> = {
    SUCCEEDED: 'Work returned', UNVERIFIED: 'Unverified', BLOCKED: 'Blocked',
    FAILED: 'Failed', CANCELLED: 'Cancelled',
  };
  const artifactStates: Record<Handoff['artifacts'][number]['state'], string> = {
    PRESENT: 'Present at handoff', MISSING: 'Not found',
    UNVERIFIED: 'Could not confirm', WRITE_OBSERVED: 'Write observed',
  };
</script>

<div class="handoff">
  <p class="provenance">
    <strong>{outcomes[handoff.outcome]}</strong>
    <span>Model: {handoff.model ?? (handoff.outcome === 'BLOCKED' ? 'Not used' : 'Not recorded')}</span>
  </p>
  <details>
    <summary>Handoff details</summary>
    {#if handoff.response.summary}<p class="write-up">{handoff.response.summary}</p>{/if}
    {#if handoff.response.ref}<p class="note">Full response saved in the session. Its sources must be verified before reuse.</p>{/if}
    {#if handoff.advisory}<p class="note">{handoff.advisory}</p>{/if}
    {#if handoff.next_steps.length}
      <p><strong>Suggested next steps</strong></p>
      <ul>
        {#each handoff.next_steps as step}
          <li>{#if step.required}<strong>Required: </strong>{/if}{step.task}</li>
        {/each}
      </ul>
    {/if}
    {#if handoff.artifacts.length}
      <p><strong>Artifacts</strong></p>
      <ul>
        {#each handoff.artifacts as artifact (artifact.path)}
          <li><code>{artifact.path}</code> — {artifactStates[artifact.state]}{#if artifact.description}: {artifact.description}{/if}</li>
        {/each}
      </ul>
    {/if}
    {#if handoff.omitted_detail}<p class="note">Some details did not fit in this handoff.</p>{/if}
  </details>
</div>

<style>
  .handoff { grid-column: 1 / -1; min-width: 0; overflow-wrap: anywhere; }
  .provenance { display: flex; flex-wrap: wrap; gap: 0 var(--ds-space-2); }
  .provenance span, .note { color: var(--ds-color-muted); }
  .write-up { white-space: pre-wrap; }
  p, ul { margin: var(--ds-space-1) 0; }
  ul { padding-inline-start: 1.2em; list-style: disc; }
  summary { cursor: pointer; width: fit-content; }
</style>
