<script lang="ts">
  import { CheckCircle2, Circle, Clock3, XCircle } from '@lucide/svelte';
  import type { GoalPlan } from '../../shared/sse/timeline.svelte';
  let { plan }: { plan: GoalPlan } = $props();
  const completed = $derived(plan.steps.filter(step => step.status === 'completed').length);
  const labels = { pending: 'Pending', running: 'Working', completed: 'Done', failed: 'Failed', cancelled: 'Cancelled' };
</script>
<section class="goal-checklist" aria-label="Current goal plan">
  <header><h3>Goal plan</h3><span>{completed} of {plan.steps.length} complete</span></header>
  <progress value={completed} max={plan.steps.length} aria-label="Plan completion"></progress>
  <ol>
    {#each plan.steps as step (step.id)}
      <li class:running={step.status === 'running'} class:done={step.status === 'completed'} class:failed={step.status === 'failed'}>
        {#if step.status === 'completed'}<CheckCircle2 size={15} aria-hidden="true" />
        {:else if step.status === 'running'}<Clock3 size={15} aria-hidden="true" />
        {:else if step.status === 'failed' || step.status === 'cancelled'}<XCircle size={15} aria-hidden="true" />
        {:else}<Circle size={15} aria-hidden="true" />{/if}
        <span>{step.task}</span><small>{labels[step.status]}</small>
      </li>
    {/each}
  </ol>
</section>
<style>
  .goal-checklist { border-top: 1px solid var(--ds-color-border-subtle); padding-block: var(--ds-space-3); margin-block: var(--ds-space-2); width: 100%; min-width: 0; font-size: var(--ds-font-nav); }
  header { display: flex; justify-content: space-between; align-items: baseline; gap: var(--ds-space-2); }
  h3 { margin: 0; font-weight: var(--ds-weight-semibold); }
  header span, small { color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  progress { display: block; width: 100%; height: 4px; accent-color: var(--ds-color-success); margin-block: var(--ds-space-2); }
  ol { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--ds-space-2); }
  li { display: grid; grid-template-columns: 17px minmax(0, 1fr) auto; gap: var(--ds-space-2); align-items: start; overflow-wrap: anywhere; }
  li.running { font-weight: var(--ds-weight-semibold); }
  li.running :global(svg), li.running small { color: var(--ds-color-accent-text); }
  li.done :global(svg) { color: var(--ds-color-success-text); }
  li.failed :global(svg) { color: var(--ds-color-danger-text); }
</style>
