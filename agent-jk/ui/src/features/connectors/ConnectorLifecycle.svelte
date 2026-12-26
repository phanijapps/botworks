<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import {
    ConnectorOperatorError, connectorOperator, type ConnectorAccount, type ConnectorLifecycleInput,
    type ConnectorLifecyclePreview, type ConnectorOperation,
  } from '../../shared/api/client';
  import { actionLabel, connectorError } from './connector-labels';

  let { account, target, token, setupBusy, onbusy, onapply, onunauthorized }: {
    account?: ConnectorAccount; target?: { id: string; scope: 'app' | 'launch'; options: ConnectorLifecycleInput['action'][]; latest_operation_id?: string }; token: string; setupBusy: boolean; onbusy: (value: boolean) => void; onapply: () => void; onunauthorized: () => void;
  } = $props();

  type Action = ConnectorLifecycleInput['action'];
  const options = $derived.by((): Action[] => {
    if (target) return target.options;
    if (account?.enabled || account?.resume?.desired_enabled && !account.retired) return ['disable', 'disconnect'];
    if (account?.retired) return ['purge'];
    return ['disconnect', 'purge'];
  });
  const targetId = $derived(target?.id ?? account?.id ?? '');
  const targetScope = $derived(target?.scope ?? 'connection');
  const title = $derived(targetScope === 'app' ? 'App lifecycle' : targetScope === 'launch' ? 'Worker launch' : 'Account lifecycle');
  let operation = $state<ConnectorOperation>();
  let preview = $state<ConnectorLifecyclePreview>();
  let pending = $state<{ id: string; payload: { input: ConnectorLifecycleInput; revision: string } }>();
  let busy = $state(false);
  let error = $state('');
  let status = $state('');
  let heading: HTMLHeadingElement | undefined = $state();
  let trigger: HTMLElement | undefined;
  const lifetime = new AbortController();
  let readGeneration = 0;

  onDestroy(() => lifetime.abort());
  $effect(() => {
    const id = target?.latest_operation_id ?? account?.latest_operation_id;
    if (id) void readOperation(id);
  });

  function setBusy(value: boolean) {
    busy = value;
    onbusy(value);
  }

  function fail(cause: unknown) {
    if (lifetime.signal.aborted) return;
    error = connectorError(cause);
    if (cause instanceof ConnectorOperatorError && cause.status === 401) onunauthorized();
  }

  async function readOperation(id: string) {
    const generation = ++readGeneration;
    try {
      const result = await connectorOperator.operation(token, id, lifetime.signal);
      if (!lifetime.signal.aborted && generation === readGeneration) operation = result;
    } catch (cause) {
      if (generation === readGeneration) fail(cause);
    }
  }

  async function assess(action: Action, source: EventTarget | null) {
    if (busy || setupBusy || pending) return;
    if (source instanceof HTMLElement) trigger = source;
    setBusy(true);
    preview = undefined;
    error = '';
    status = '';
    try {
      const next = await connectorOperator.preview(token, { action, scope: targetScope, target_id: targetId }, lifetime.signal);
      if (lifetime.signal.aborted) return;
      if (next.input.target_id !== targetId || next.input.scope !== targetScope || next.input.action !== action ||
        (targetScope === 'connection' && (next.affected.length !== 1 || next.affected[0]?.connection_id !== targetId)) ||
        (targetScope === 'app' && next.affected.some(item => item.app_id !== targetId)) ||
        (targetScope === 'launch' && next.affected.some(item => item.launch_id !== targetId))) {
        error = 'The preview did not describe the selected account.';
        return;
      }
      preview = next;
      await tick();
      heading?.focus();
    } catch (cause) {
      fail(cause);
    } finally {
      setBusy(false);
    }
  }

  function dismiss() {
    preview = undefined;
    trigger?.focus();
  }

  async function confirm() {
    if (!preview || preview.blockers.length || pending || busy || setupBusy) return;
    pending = { id: crypto.randomUUID(), payload: { input: preview.input, revision: preview.revision } };
    await applyPending();
  }

  function applied(result: ConnectorOperation) {
    if (lifetime.signal.aborted) return;
    ++readGeneration;
    operation = result;
    pending = undefined;
    preview = undefined;
    status = 'Connector change recorded.';
    onapply();
    void tick().then(() => heading?.focus());
  }

  async function applyPending() {
    if (!pending || busy || setupBusy) return;
    const { id, payload } = pending;
    setBusy(true);
    error = '';
    status = '';
    let restoreFocus = false;
    try {
      applied(await connectorOperator.apply(token, id, payload, lifetime.signal));
    } catch (cause) {
      if (cause instanceof ConnectorOperatorError && cause.status >= 400 && cause.status < 500) {
        pending = undefined;
        preview = undefined;
        restoreFocus = true;
        onapply();
      }
      fail(cause);
    } finally {
      setBusy(false);
      if (restoreFocus) {
        await tick();
        trigger?.focus();
      }
    }
  }

  async function checkPending() {
    if (!pending || busy || setupBusy) return;
    setBusy(true);
    error = '';
    try {
      applied(await connectorOperator.operation(token, pending.id, lifetime.signal));
    } catch (cause) {
      if (cause instanceof ConnectorOperatorError && cause.status === 404) {
        error = 'The daemon has no record of this operation yet. You can retry the same request.';
      } else {
        fail(cause);
      }
    } finally {
      setBusy(false);
    }
  }
</script>

<section class="lifecycle" aria-label={title} aria-busy={busy}>
  <h4>{title}</h4>
  {#if account && !account.enabled && !account.retired && !account.activation}
    <p class="muted">{account.app_paused ? 'Open app settings to resume the app.' : 'Reactivation requires an approved newer registration generation and worker credential.'}</p>
  {/if}
  <div class="actions">
    {#each options as action (action)}
      <button type="button" class="studio-btn" disabled={busy || setupBusy || pending !== undefined}
        onclick={(event) => void assess(action, event.currentTarget)}>{actionLabel[action]}…</button>
    {/each}
  </div>
  {#if preview}
    <div class="impact">
      <h5 tabindex="-1" bind:this={heading}>Review {actionLabel[preview.input.action].toLowerCase()} for {preview.input.target_id}</h5>
      {#each preview.affected as impact (impact.connection_id)}
        <p>Affected account <strong>{impact.connection_id}</strong></p>
        <dl class="counts">
          <div><dt>Pending events</dt><dd>{impact.pending_events}</dd></div>
          <div><dt>Queued or leased jobs</dt><dd>{impact.pending_jobs}</dd></div>
          <div><dt>Begun jobs</dt><dd>{impact.begun_jobs}</dd></div>
          <div><dt>Unknown outcomes</dt><dd>{impact.unknown_jobs.length}</dd></div>
        </dl>
      {/each}
      {#if preview.input.action === 'uninstall' || preview.input.action === 'remove_app'}<p class="muted">This unregisters the selected scope. Installed package files remain available for maintenance.</p>{/if}
      {#if preview.managed_files.length}
        <p>Managed files</p>
        <ul>{#each preview.managed_files as file (file)}<li>{file}</li>{/each}</ul>
      {/if}
      {#if preview.cleanup.length}
        <ul>{#each preview.cleanup as entry (JSON.stringify(entry))}
          <li>{entry.resource_id} · {entry.status.replaceAll('_', ' ')}</li>
        {/each}</ul>
      {/if}
      {#if preview.blockers.length}
        <p class="form-error">Blocked by current connector state.</p>
        <ul>{#each preview.blockers as blocker (blocker)}<li>{blocker.replaceAll('_', ' ')}</li>{/each}</ul>
      {/if}
      {#if !pending}
        <div class="actions">
          <button class="studio-btn" type="button" onclick={dismiss} disabled={busy}>Cancel preview</button>
          <button class="studio-btn danger" type="button"
            disabled={busy || setupBusy || preview.blockers.length > 0} onclick={() => void confirm()}>
            Confirm {actionLabel[preview.input.action].toLowerCase()}
          </button>
        </div>
      {/if}
    </div>
  {/if}
  {#if pending}
    <div class="actions">
      <button class="studio-btn" disabled={busy || setupBusy} onclick={() => void checkPending()}>Check operation</button>
      <button class="studio-btn" disabled={busy || setupBusy} onclick={() => void applyPending()}>Retry same operation</button>
    </div>
  {/if}
  {#if operation}
    <div class="impact">
      {#if !preview}<h5 tabindex="-1" bind:this={heading}>Latest operation</h5>{:else}<h5>Latest operation</h5>{/if}
      <p>{actionLabel[operation.preview.input.action]} · {operation.preview.input.scope} {operation.preview.input.target_id} · {operation.local_status} · {new Date(operation.applied_at).toLocaleString()}</p>
      {#each operation.affected as item (item.connection_id)}
        {#if item.drain_until}<p class="muted">Drain until {new Date(item.drain_until).toLocaleString()}.</p>{/if}
        {#if item.unknown_jobs.length}<p class="muted">{item.unknown_jobs.length} unresolved job outcomes.</p>{/if}
      {/each}
      {#if operation.cleanup.length}
        <ul>{#each operation.cleanup as entry (JSON.stringify(entry))}
          <li>{entry.resource_id} · {entry.status.replaceAll('_', ' ')}</li>
        {/each}</ul>
      {/if}
      <div><button class="studio-btn" disabled={busy} onclick={() => operation && void readOperation(operation.operation_id)}>Refresh operation status</button></div>
    </div>
  {/if}
  {#if error}<p class="form-error" role="alert">{error}</p>{/if}
  {#if status}<p role="status">{status}</p>{/if}
</section>

<style>
  .lifecycle, .impact { display: grid; gap: var(--ds-space-3); }
  h4, h5 { font-weight: var(--ds-weight-semibold); }
  .impact { padding: var(--ds-space-3); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); }
  .counts { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 8rem), 1fr)); gap: var(--ds-space-2); }
  .counts dt { color: var(--ds-color-muted); }
  .counts dd { margin: 0; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--ds-space-2); }
  ul { padding-inline-start: var(--ds-space-4); }
</style>
