<script lang="ts">
  import { ClipboardList } from '@lucide/svelte';
  import CapabilityCard from './CapabilityCard.svelte';
  import { getDistillationStatus, retryDistillation, type DistillationStatus } from '../../../shared/api/client';
  import { badge, formatWhen, gone, lastPassLine, reasonFor, retryLabel, retryOutcome, shortId, tally } from './distillation-health';

  // Distillation health (knowledge-graph A4): what became of every session
  // the worker has seen, every dead letter with WHY it died, and the
  // operator's re-queue. The badge is read as soon as the card exists —
  // collapsed or not — so a dead-lettering worker is visible without
  // opening anything. The one mutation here is the re-queue: an explicit
  // operator action on a loopback route, confirmed before it runs.
  let open = $state(false);
  let status = $state<DistillationStatus | null>(null);
  let error = $state('');
  let retrying = $state(false);
  let outcome = $state('');
  let confirm = $state(false);

  const health = $derived(badge(status, error));
  const summary = $derived(error ? 'could not read the worker' : tally(status));
  const label = $derived(retryLabel(status));
  const list = $derived(status?.dead_sessions ?? []);
  const goneCount = $derived(gone(list).length);

  // A failed read keeps the last good reading and shows the error, so one
  // dropped request never flips a live tally to "unknown".
  async function load() {
    error = '';
    try {
      status = await getDistillationStatus();
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  // A runtime state, not a setting: read on creation and on every open. The
  // worker runs every five minutes; a pass changes the tally, so an open
  // card refreshes itself at that pace — never faster, never when closed.
  $effect(() => {
    void load();
  });
  $effect(() => {
    if (!open) return;
    void load();
    const timer = setInterval(() => void load(), 30000);
    return () => clearInterval(timer);
  });

  // Clear the markers of dead letters whose sessions no longer exist: nothing to retry,
  // and they would sit here forever. A cleared marker cannot re-distil a session that
  // is not there — the daemon lists only sessions it holds.
  async function dismissGone() {
    retrying = true;
    outcome = '';
    try {
      outcome = retryOutcome(await retryDistillation({ dismiss_gone: true }));
      await load();
    } catch (e) {
      outcome = e instanceof Error ? e.message : String(e);
    } finally {
      retrying = false;
    }
  }

  async function retry() {
    retrying = true;
    outcome = '';
    confirm = false;
    try {
      const res = await retryDistillation({ all: true });
      outcome = retryOutcome(res);
      await load();
    } catch (e) {
      outcome = e instanceof Error ? e.message : String(e);
    } finally {
      retrying = false;
    }
  }
</script>

<CapabilityCard
  icon={ClipboardList}
  title="Distillation health"
  description="What became of the sessions the memory worker has seen"
  badge={health.label}
  badgeTone={health.tone}
  summary={summary}
  bind:open
>
  {#if error}
    <p class="muted" role="alert" style="font-size:var(--ds-font-nav)">Could not read the worker: {error}</p>
    <div class="actions"><button class="secondary" onclick={() => void load()}>Retry</button></div>
  {:else if !status}
    <p class="muted" role="status" style="font-size:var(--ds-font-nav)">Reading the daemon…</p>
  {:else}
    <dl class="kv">
      <dt>Distilled</dt>
      <dd>{status.ok}</dd>
      <dt>Dead-lettered</dt>
      <dd>{status.dead}{#if status.dead > 0 && list.length > 0}<span class="muted"> — {list.length - goneCount} recoverable{#if goneCount > 0} · {goneCount} gone (their sessions no longer exist){/if}</span>{/if}</dd>
      <dt>Retrying</dt>
      <dd>{status.retry}</dd>
      <dt>Last pass</dt>
      <dd>{lastPassLine(status.last_pass)}</dd>
    </dl>

    {#if outcome}
      <p class="muted" role="status" style="font-size:var(--ds-font-nav)">{outcome}</p>
    {/if}

    {#if list.length > 0}
      <p class="muted list-label" style="font-size:var(--ds-font-nav)">Dead-lettered sessions, newest first</p>
      <ul class="dead" aria-label="Dead-lettered sessions">
        {#each list as s (s.session_id)}
          <li class="dead-row">
            <span class="when muted">{formatWhen(s.at)}</span>
            <code class="sid">{shortId(s.session_id)}</code>
            <span class="why">{reasonFor(s)}</span>
            {#if s.session_gone}<span class="muted attempts">session gone</span>{:else if s.attempts > 0}<span class="muted attempts">{s.attempts} attempt{s.attempts === 1 ? '' : 's'}</span>{/if}
          </li>
        {/each}
      </ul>
    {/if}

    {#if label}
      <div class="actions">
        {#if confirm}
          <button class="primary" onclick={() => void retry()} disabled={retrying}>{retrying ? 'Re-queueing…' : 'Confirm'}</button>
          <button class="secondary" onclick={() => (confirm = false)} disabled={retrying}>Cancel</button>
        {:else}
          <button class="secondary" onclick={() => (confirm = true)} disabled={retrying}>{label}</button>
        {/if}
      </div>
      <p class="muted" style="font-size:var(--ds-font-nav)">Re-queuing clears the failed markers so the next pass distils those sessions again; it costs one completion per session.</p>
    {:else if status.dead > 0}
      <p class="muted" style="font-size:var(--ds-font-nav)">None of these can be re-queued: their transcripts are gone.</p>
    {/if}
    {#if goneCount > 0}
      <div class="actions">
        <button class="secondary" onclick={() => void dismissGone()} disabled={retrying}>{retrying ? 'Clearing…' : `Clear ${goneCount} gone`}</button>
      </div>
      <p class="muted" style="font-size:var(--ds-font-nav)">Clearing removes the markers of sessions that no longer exist; nothing is re-queued and no completion is spent.</p>
    {/if}
  {/if}
</CapabilityCard>

<style>
  .kv { display: grid; grid-template-columns: max-content 1fr; gap: var(--ds-space-1) var(--ds-space-4); margin: 0; font-size: var(--ds-font-nav); }
  .kv dt { color: var(--ds-color-muted); font-weight: 500; }
  .kv dd { margin: 0; }
  .actions { display: flex; align-items: center; gap: var(--ds-space-2); flex-wrap: wrap; margin-top: var(--ds-space-3); }
  .list-label { margin: var(--ds-space-3) 0 var(--ds-space-1); }
  .dead { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--ds-space-1); max-height: 18rem; overflow-y: auto; font-size: var(--ds-font-nav); }
  .dead-row { display: grid; grid-template-columns: max-content max-content 1fr max-content; gap: var(--ds-space-2); align-items: baseline; padding: var(--ds-space-1) 0; border-top: 1px solid var(--ds-color-border-subtle); }
  .dead-row:first-child { border-top: 0; }
  .when { white-space: nowrap; }
  .sid { font-size: var(--ds-font-mono); }
  .why { overflow-wrap: anywhere; }
  .attempts { white-space: nowrap; }
</style>
