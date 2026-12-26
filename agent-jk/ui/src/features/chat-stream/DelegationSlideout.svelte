<script lang="ts">
  // The delegation slideout (delegation-pills): a drawer over the chat
  // area showing one delegation — the agent and its task, its cost when
  // the session's executions know it, the agent's calls (the Work tab's
  // step tree over the delegation's rows), and the report it returned.
  // Focus moves in on open and returns to the pill on close; Escape and
  // the close button close it.
  import { X, Users } from '@lucide/svelte';
  import WorkSteps from './WorkSteps.svelte';
  import { renderMarkdown } from '../../shared/markdown/render';
  import { fmtDuration } from '../../entities/timeline-event/duration';
  import { fmtTokens } from '../../shared/ui/format';
  import { taskGist } from './steps';
  import type { DelegationGroup } from './delegation-groups';
  import type { SessionExecution } from '../../shared/api/client';
  import type { ExecutionTelemetry } from '../../shared/sse/timeline.svelte';

  let {
    group,
    executions = [],
    telemetry,
    onclose,
  }: {
    group: DelegationGroup;
    executions?: SessionExecution[];
    telemetry?: ExecutionTelemetry;
    onclose: () => void;
  } = $props();

  let panel = $state<HTMLDivElement | null>(null);
  const groupGist = $derived(taskGist(group.task, 160) || `Delegated to ${group.agent}`);

  // The child's execution row (cost/status), matched by execution id.
  const exec = $derived(
    group.executionId ? executions.find((e) => e.id === group.executionId) : undefined,
  );
  const current = $derived(telemetry ?? exec?.telemetry);
  const modelSource = $derived(({ user: 'Selected by you', ward: 'Workspace setting', agent_pin: 'Agent setting', intent: 'Task assignment', inherited: 'Inherited from parent', fallback: 'Fallback' } as Record<string, string>)[current?.model_source ?? ''] ?? 'Unknown');
  let clock = $state(Date.now());
  $effect(() => {
    if (!current || ['completed', 'partial', 'failed', 'cancelled'].includes(current.phase)) return;
    clock = Date.now();
    const timer = setInterval(() => { clock = Date.now(); }, 1000);
    return () => clearInterval(timer);
  });
  const phaseText = $derived.by(() => {
    if (!current) return '';
    const labels: Record<ExecutionTelemetry['phase'], string> = {
      queued: 'Queued', running: 'Working', model: 'Waiting for model', waiting: 'Still waiting for the model', tool: 'Using a tool',
      completed: 'Completed', partial: 'Partial', failed: 'Failed', cancelled: 'Cancelled', unknown: 'Phase unknown',
    };
    const active = !['completed', 'partial', 'failed', 'cancelled'].includes(current.phase);
    const since = Date.parse(current.observed_at);
    const delta = active && Number.isFinite(since) ? Math.max(0, clock - since) : 0;
    const elapsed = (current.elapsed_ms ?? 0) + delta;
    const duration = current.elapsed_ms === undefined ? '' : fmtDuration(elapsed);
    const phaseDuration = current.phase_elapsed_ms === undefined ? '' : fmtDuration(current.phase_elapsed_ms + delta);
    return [labels[current.phase], phaseDuration ? `${phaseDuration} in phase` : '', duration ? `${duration} total` : ''].filter(Boolean).join(' · ');
  });
  const breakdown = $derived.by(() => {
    if (!current?.phase_durations_ms) return '';
    const active = !['completed', 'partial', 'failed', 'cancelled'].includes(current.phase);
    const observed = Date.parse(current.observed_at);
    const delta = active && Number.isFinite(observed) ? Math.max(0, clock - observed) : 0;
    const phases = [
      ['model', 'Model'], ['waiting', 'Waiting'], ['tool', 'Tools'], ['running', 'Other work'],
    ] as const;
    return phases.map(([key, label]) => {
      const recorded = current.phase_durations_ms?.[key];
      if (recorded === undefined && current.phase !== key) return '';
      const duration = fmtDuration((recorded ?? 0) + (current.phase === key ? delta : 0));
      return duration ? `${label}: ${duration}` : '';
    }).filter(Boolean).join(' · ');
  });
  const budgetText = $derived.by(() => {
    if (current?.budget_remaining_ms === undefined) return 'Not available';
    const active = !['completed', 'partial', 'failed', 'cancelled'].includes(current.phase);
    const observed = Date.parse(current.observed_at);
    const delta = active && Number.isFinite(observed) ? Math.max(0, clock - observed) : 0;
    return fmtDuration(Math.max(0, current.budget_remaining_ms - delta)) || '0s';
  });
  const cost = $derived.by<string>(() => {
    const e = exec;
    if (!e) return group.done ? 'completed' : 'running';
    const parts = [e.status];
    if (e.tokens_in || e.tokens_out) parts.push(`${fmtTokens(e.tokens_in)} → ${fmtTokens(e.tokens_out)} tokens`);
    if (e.started_at && e.finished_at) {
      const d = fmtDuration(Date.parse(e.finished_at) - Date.parse(e.started_at));
      if (d) parts.push(d);
    }
    return parts.join(' · ');
  });

  $effect(() => {
    panel?.focus(); // focus moves in; the pill gets it back on close
  });
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="backdrop" onclick={onclose}>
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <div
    class="slideout"
    role="dialog"
    aria-modal="true"
    aria-label={`Delegation to ${group.agent}`}
    tabindex="-1"
    bind:this={panel}
    onclick={(e) => e.stopPropagation()}
    onkeydown={(e) => {
      // Escape closes (handled here: focus lives inside the panel).
      if (e.key === 'Escape') {
        onclose();
        return;
      }
      // Modal by declaration, modal by behaviour: Tab wraps inside the
      // panel so focus never leaves the drawer while it is open.
      if (e.key === 'Tab' && panel) {
        // Native <summary> is focusable too (the task disclosure).
        const focusables = [...panel.querySelectorAll<HTMLElement>('button, [href], input, select, textarea, summary, [tabindex]:not([tabindex="-1"])')]
          .filter((el) => !el.hasAttribute('disabled') && el.offsetParent !== null);
        if (focusables.length === 0) {
          e.preventDefault();
          return;
        }
        const first = focusables[0];
        const last = focusables[focusables.length - 1];
        const active = document.activeElement as HTMLElement | null;
        if (e.shiftKey && (active === first || active === panel)) {
          e.preventDefault();
          last.focus();
        } else if (!e.shiftKey && active === last) {
          e.preventDefault();
          first.focus();
        }
      }
    }}
  >
    <header class="head">
      <h2 class="who"><Users size={16} aria-hidden="true" /><strong>{group.agent}</strong></h2>
      <span class="cost">{cost}</span>
      <button type="button" class="icon-button" aria-label="Close delegation" onclick={onclose}><X size={16} /></button>
    </header>
    {#if current}
      <div class="telemetry">
        <p><strong>Progress:</strong> {phaseText}</p>
        {#if current.termination_reason === 'deadline_exceeded'}<p>Time limit reached; work may be incomplete.</p>{:else if current.termination_reason === 'model_timeout'}<p>The model took too long to respond; work may be incomplete.</p>{/if}
        {#if breakdown}<p><strong>Time spent:</strong> {breakdown}</p>{/if}
        <p><strong>Model:</strong> {current.model ?? 'Unknown'}</p>
        <p><strong>Selection:</strong> {modelSource}</p>
        {#if current.model_reason}<p><strong>Reason:</strong> {current.model_reason}</p>{/if}
        <p><strong>Completed-call usage:</strong>
          {#if current.usage_status === 'available' && current.tokens_in !== undefined && current.tokens_out !== undefined}
            {fmtTokens(current.tokens_in)} → {fmtTokens(current.tokens_out)} tokens
          {:else if current.usage_status === 'pending'}Pending
          {:else}Unknown{/if}
        </p>
        <p><strong>Time budget:</strong> {budgetText}</p>
      </div>
    {/if}
    {#if group.task}
      <!-- A one-line gist; the full task on demand (it can run to
           thousands of characters, ward preamble included). -->
      <details class="task">
        <summary title={group.task}>{groupGist}</summary>
        <pre class="task-full">{group.task}</pre>
      </details>
    {/if}
    <section class="calls" aria-label="Calls">
      <h3>Calls</h3>
      {#if group.rows.some((r) => r.role === 'assistant' && r.tool_calls)}
        <WorkSteps messages={group.rows} />
      {:else}
        <p class="calls-empty">{group.done ? 'No tool calls — the agent answered directly.' : 'No tool calls yet.'}</p>
      {/if}
    </section>
    <section class="report" aria-label="Report">
      <h3>Report</h3>
      {#if group.done}
        <div class="report-body">{@html renderMarkdown(group.report)}</div>
      {:else}
        <p class="muted small">Running — the report lands here when the agent returns.</p>
      {/if}
    </section>
  </div>
</div>

<style>
  .backdrop { position: fixed; inset: 0; background: var(--ds-color-overlay); z-index: 40; display: flex; justify-content: flex-end; }
  .slideout { width: min(540px, 92vw); height: 100%; background: var(--ds-color-surface); border-left: 1px solid var(--ds-color-border); box-shadow: -12px 0 32px var(--ds-color-overlay); display: flex; flex-direction: column; outline: none; animation: slide-in .18s ease-out; }
  @keyframes slide-in { from { transform: translateX(24px); opacity: 0; } to { transform: none; opacity: 1; } }
  @media (prefers-reduced-motion: reduce) { .slideout { animation: none; } }
  .head { display: flex; align-items: center; gap: .6rem; padding: .8rem 1rem; border-bottom: 1px solid var(--ds-color-border); }
  .who { margin: 0; font: inherit; display: inline-flex; align-items: center; gap: .45rem; color: var(--ds-color-accent-text); }
  .who strong { color: var(--ds-color-text); }
  .cost { margin-left: auto; color: var(--ds-color-muted); font-size: .78rem; font-variant-numeric: tabular-nums; }
  .telemetry { padding: .6rem 1rem; border-bottom: 1px solid var(--ds-color-border); color: var(--ds-color-muted); font-size: .8rem; font-variant-numeric: tabular-nums; }
  .telemetry p { margin: .2rem 0; overflow-wrap: anywhere; }
  .task { margin: 0; padding: .55rem 1rem; color: var(--ds-color-muted); font-size: .82rem; border-bottom: 1px dashed var(--ds-color-border); }
  .task > summary { cursor: pointer; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .task-full { margin: .5rem 0 0; padding: .6rem .7rem; max-height: 12rem; overflow: auto; white-space: pre-wrap; font: inherit; font-size: .78rem; border-radius: 8px; background: var(--ds-color-hover); }
  .calls, .report { padding: .7rem 1rem; overflow: auto; }
  .calls-empty { margin: 0; color: var(--ds-color-muted); font-size: .8rem; }
  .calls { flex: 0 0 auto; max-height: 45%; }
  .report { flex: 1 1 auto; border-top: 1px solid var(--ds-color-border); }
  h3 { margin: 0 0 .4rem; font-size: .66rem; text-transform: uppercase; letter-spacing: .06em; color: var(--ds-color-muted); }
  .report-body { font-size: .9rem; line-height: 1.5; }
  .report-body :global(> :first-child) { margin-top: 0; }
  .muted { color: var(--ds-color-muted); }
  .small { font-size: .78rem; }
</style>
