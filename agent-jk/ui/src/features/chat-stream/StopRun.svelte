<script lang="ts">
  import { onDestroy, untrack, type Snippet } from 'svelte';
  import { Square, LoaderCircle } from '@lucide/svelte';
  import { cancelSession, lookupSessionState } from '../../shared/api/client';
  import type { Timeline } from '../../shared/sse/timeline.svelte';
  import type { ComposerRunSnapshot } from './composer-activity.svelte';

  let { sessionId, timeline, sending, starting, canUpdate, sendAction, oncontrol, onnotice, onstopfocus, onactivity, onsnapshot }: {
    sessionId: string; timeline: Timeline; sending: boolean;
    starting: boolean;
    canUpdate: boolean;
    sendAction: Snippet<[boolean]>;
    oncontrol: (sessionId: string, runId: string | undefined, stopping: boolean, verified: boolean, settling: boolean) => void;
    onnotice: (message: string) => void; onstopfocus: () => void;
    onactivity?: (sessionId: string, active: boolean | undefined) => void;
    onsnapshot?: (sessionId: string, snapshot: ComposerRunSnapshot | null) => void;
  } = $props();

  let runId = $state<string>();
  let verified = $state(false);
  let settling = $state(false);
  let unavailable = $state(false);
  let stop = $state<{ id: string; accepted: boolean }>();
  let snapshotRequest: AbortController | undefined;
  let stopRequest: AbortController | undefined;
  let destroyed = false;
  let wasConnected = false;

  async function refresh(replace = false) {
    if (destroyed || (snapshotRequest && !replace)) return;
    snapshotRequest?.abort();
    const request = new AbortController();
    snapshotRequest = request;
    const deadline = setTimeout(() => request.abort(), 2500);
    const result = await lookupSessionState(sessionId, request.signal);
    const state = result.status === 'found' ? result.state : null;
    clearTimeout(deadline);
    if (destroyed || snapshotRequest !== request) return;
    snapshotRequest = undefined;
    verified = result.status !== "unavailable";
    unavailable = !verified;
    runId = state?.cancellable_run_id;
    settling = !runId && state?.run_busy === true;
    if (stop && runId && runId !== stop.id) {
      stopRequest?.abort();
      stopRequest = undefined;
      stop = undefined;
    } else if (stop?.accepted && result.status !== "unavailable" && !runId && (state?.run_busy === false || (state?.run_busy === undefined && !state?.executions?.some(
      (execution) => execution.role === 'root' && execution.status === 'running',
    )))) stop = undefined;
    if (onsnapshot) {
      const root = state?.executions?.filter((execution) => execution.role === 'root').at(-1);
      onsnapshot(sessionId, result.status !== 'unavailable' ? {
        runId,
        finishing: settling || (state?.run_busy === undefined && root?.status === 'running'),
        terminalAt: root?.finished_at ? Date.parse(root.finished_at) : 0,
      } : null);
    }
  }

  function invalidate(report = false) {
    snapshotRequest?.abort();
    snapshotRequest = undefined;
    verified = false;
    settling = false;
    unavailable = report;
    runId = undefined;
    if (report) onsnapshot?.(sessionId, null);
  }

  $effect(() => {
    const connected = timeline.connected;
    const localSend = sending;
    untrack(() => {
      if (!connected) invalidate(wasConnected);
      wasConnected = connected;
      void refresh(true);
    });
    // A bounded fallback covers a lost frame or a start during SSE replay.
    const poll = setInterval(() => void refresh(), localSend ? 500 : 2000);
    return () => clearInterval(poll);
  });

  $effect(() => {
    const active = runId || stop || settling ? true : verified ? false : undefined;
    untrack(() => onactivity?.(sessionId, active));
  });

  $effect(() => {
    const id = runId;
    const stopping = !!stop;
    const known = verified;
    const busy = settling;
    untrack(() => oncontrol(sessionId, id, stopping, known, busy));
  });

  let actions: HTMLDivElement;
  const actionState = $derived(stop ? 'stopping' : runId ? 'running' : settling ? 'settling' : starting ? 'starting' : !verified ? 'checking' : 'idle');
  let previousState = '';
  $effect.pre(() => {
    const next = actionState;
    if (previousState && previousState !== next && actions?.contains(document.activeElement)) {
      onstopfocus();
    }
    previousState = next;
  });

  $effect(() => timeline.onFrame((event) => {
    if (!event.replayed && event.kind === 'session') void refresh(true);
  }));

  onDestroy(() => {
    destroyed = true;
    invalidate();
    stopRequest?.abort();
  });

  async function requestStop() {
    const id = runId;
    if (!id || stop) return;
    stop = { id, accepted: false };
    onstopfocus();
    const request = new AbortController();
    stopRequest = request;
    const deadline = setTimeout(() => request.abort(), 5000);
    const accepted = await cancelSession(sessionId, id, request.signal);
    clearTimeout(deadline);
    if (destroyed || stopRequest !== request) return;
    if (accepted) {
      stop = { id, accepted: true };
      onnotice('Stop requested.');
    } else {
      invalidate();
    }
    await refresh(true);
    if (destroyed || stopRequest !== request) return;
    stopRequest = undefined;
    if (!accepted) {
      stop = undefined;
      if (runId === id) onnotice('Could not stop the run. Try again.');
    }
  }
</script>

<svelte:window onoffline={() => invalidate(true)} ononline={() => void refresh(true)} />

<div class="composer-actions" data-state={actionState} bind:this={actions}>
  {#if stop && (!runId || runId === stop.id)}
    <button type="button" class="stop-btn busy" disabled aria-label="Stopping run" title="Stopping run">
      <LoaderCircle size={17} aria-hidden="true" />
    </button>
  {:else if runId}
    {#if canUpdate}{@render sendAction(true)}{/if}
    <button type="button" class="stop-btn" onclick={() => void requestStop()} aria-label="Stop run" title="Stop run">
      <Square size={15} fill="currentColor" aria-hidden="true" />
    </button>
  {:else if settling}
    <button type="button" class="starting-btn busy" disabled aria-label="Run in progress" title="Run in progress">
      <LoaderCircle size={17} aria-hidden="true" />
    </button>
  {:else if starting}
    <button type="button" class="starting-btn busy" disabled aria-label="Starting run" title="Starting run">
      <LoaderCircle size={17} aria-hidden="true" />
    </button>
  {:else if !verified}
    <button type="button" class="starting-btn" class:busy={!unavailable} disabled
      aria-label={unavailable ? 'Run status unavailable' : 'Checking run status'}
      title={unavailable ? 'Run status unavailable' : 'Checking run status'}>
      <LoaderCircle size={17} aria-hidden="true" />
    </button>
  {:else}
    {@render sendAction(false)}
  {/if}
</div>

<style>
  .composer-actions{display:flex;align-items:center;gap:5px;flex:none;margin-inline-start:auto;}
  .stop-btn,.starting-btn{display:grid;place-items:center;width:34px;height:34px;border-radius:7px;border:1px solid var(--ds-color-border-strong);background:var(--ds-color-surface);color:var(--ds-color-danger-text);flex:none;}
  .stop-btn:enabled{cursor:pointer;}
  .stop-btn:enabled:hover{background:var(--ds-color-danger-soft);border-color:transparent;}
  .starting-btn,.stop-btn:disabled{color:var(--ds-color-muted);}
  .busy :global(svg){animation:composer-action-spin 1s linear infinite;}
  @keyframes composer-action-spin{to{transform:rotate(360deg)}}
  @media(max-width:600px), (max-width:1000px) and (max-height:500px){
    .stop-btn,.starting-btn{width:44px;height:44px;min-width:44px;}
    .composer-actions{gap:4px;}
  }
  @media(prefers-reduced-motion:reduce),(forced-colors:active){.busy :global(svg){animation:none;}}
</style>
