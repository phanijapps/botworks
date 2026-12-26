<script lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { onMount } from 'svelte';
  import { RefreshCw } from '@lucide/svelte';
  import { connectorMobile, listConnectorSummaries, ConnectorOperatorError, type ConnectorMobileView, type ConnectorSummary } from '../../shared/api/client';
  import { connectorError } from './connector-labels';
  import ConnectorActivation from './ConnectorActivation.svelte';

  const storageKey = 'karta-mobile-connector-session';
  const lifetime = new AbortController();
  let summaries = $state<ConnectorSummary[]>();
  let view = $state<ConnectorMobileView>();
  let credential = $state('');
  let code = $state('');
  let busy = $state(false);
  let activating = $state(false);
  let error = $state('');

  onMount(() => {
    try { credential = sessionStorage.getItem(storageKey) ?? ''; } catch { /* Session memory is sufficient. */ }
    void refresh();
    const timer = setInterval(() => { if (credential && !busy && !activating) void refresh(); }, 2500);
    return () => { clearInterval(timer); lifetime.abort(); };
  });

  function forget() {
    credential = ''; code = ''; view = undefined;
    try { sessionStorage.removeItem(storageKey); } catch { /* Session memory is sufficient. */ }
  }

  async function refresh() {
    if (busy || lifetime.signal.aborted) return;
    busy = true;
    error = '';
    try {
      summaries = await listConnectorSummaries(lifetime.signal);
      if (credential) {
        view = await connectorMobile.view(credential, lifetime.signal);
        code = view.approval.code ?? '';
      }
    } catch (failure) {
      if (lifetime.signal.aborted) return;
      if (failure instanceof ConnectorOperatorError && failure.status === 401) forget();
      error = connectorError(failure);
    } finally { busy = false; }
  }

  async function requestAccess() {
    if (busy) return;
    busy = true;
    error = '';
    try {
      const result = await connectorMobile.request(lifetime.signal);
      credential = result.credential;
      code = result.code;
      view = { approval: { state: 'pending', code }, offers: [] };
      try { sessionStorage.setItem(storageKey, credential); } catch { /* Session memory is sufficient. */ }
    } catch (failure) { if (!lifetime.signal.aborted) error = connectorError(failure); }
    finally { busy = false; }
  }
</script>

<section class="workspace-page" aria-label="Connectors" aria-busy={busy || activating}>
  <header class="workspace-page-head">
    <h1>Connectors</h1>
    <button class="icon-button" type="button" onclick={() => void refresh()} disabled={busy || activating} aria-label="Refresh connectors" title="Refresh connectors"><RefreshCw size={16} aria-hidden="true" /></button>
  </header>
  {#if view?.approval.state === 'approved'}
    <p class="muted">Mobile activation approved. Import and other management controls are available on the host.</p>
  {:else if credential && code}
    <div class="access">
      <p>Open Connectors in {brand.name} desktop and approve the matching code.</p>
      <strong class="code">{code}</strong>
      <p class="muted" role="status">Waiting for approval…</p>
    </div>
  {:else}
    <div class="access">
      <p class="muted">Request mobile access to enable installed connectors.</p>
      <button class="studio-btn" disabled={busy} onclick={() => void requestAccess()}>Request mobile access</button>
    </div>
  {/if}
  {#if summaries}
    {#if summaries.length === 0}<p class="muted">No connectors yet.</p>
    {:else}
      <ul class="registry summary-list" aria-label="Registered connectors">
        {#each summaries as entry (entry.id)}
          {@const offers = view?.offers.filter((offer) => offer.app_id === entry.id) ?? []}
          <li class="registry-app">
            <div class="summary-row"><strong>{entry.label}</strong><span class="muted">{entry.runtime_state === 'attention_required' ? 'Attention required' : entry.runtime_state === 'retry_wait' ? 'Recovering' : entry.runtime_state === 'starting' ? 'Starting' : entry.runtime_state === 'temporary' ? 'Temporary' : entry.runtime_state === 'paused' ? 'Paused' : entry.enabled ? 'Enabled' : entry.desired_enabled ? 'Stopped' : 'Disabled'}</span></div>
            {#each offers as offer (offer.id)}
              {#if offers.length > 1}<h3>{offer.id}</h3>{/if}
              <ConnectorActivation account={offer} token={credential} disabled={busy || activating} persistent={false} activateConnector={connectorMobile.activate}
                onbusy={(value) => activating = value} onenabled={() => void refresh()} onunauthorized={() => { forget(); void refresh(); }} />
            {/each}
          </li>
        {/each}
      </ul>
    {/if}
  {:else if busy}<p role="status" class="muted">Loading connectors…</p>{/if}
  {#if error}<p role="alert" class="form-error">{error}</p>{/if}
</section>

<style>
  .access { display: grid; gap: var(--ds-space-3); padding-block-end: var(--ds-space-4); border-block-end: 1px solid var(--ds-color-border); }
  .registry-app { display: grid; gap: var(--ds-space-3); padding-block: var(--ds-space-4); border-block-end: 1px solid var(--ds-color-border); }
  .access > button { justify-self: start; }
  .code { font-family: var(--ds-font-mono, monospace); font-size: 1.25rem; overflow-wrap: anywhere; }
  .registry { display: grid; gap: 0; }
  .summary-list { padding: 0; margin: 0; list-style: none; }
  .summary-row { display: flex; justify-content: space-between; gap: var(--ds-space-2); align-items: center; overflow-wrap: anywhere; }
</style>
