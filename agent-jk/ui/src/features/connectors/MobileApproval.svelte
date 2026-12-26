<script lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { onMount } from 'svelte';
  import { connectorOperator, type ConnectorMobileApproval } from '../../shared/api/client';
  import { connectorError } from './connector-labels';
  let { token, onclosed }: { token: string; onclosed: () => void } = $props();
  let approval = $state<ConnectorMobileApproval>();
  let error = $state('');
  let busy = $state(false);
  let announcement = $state('');
  const lifetime = new AbortController();

  onMount(() => {
    void refresh();
    const timer = setInterval(() => { if (!busy) void refresh(); }, 3000);
    return () => { clearInterval(timer); lifetime.abort(); };
  });

  function project(next: ConnectorMobileApproval) {
    if (approval?.state !== next.state) {
      if (next.state === 'pending') announcement = 'Mobile activation approval requested.';
      else if (next.state === 'approved') announcement = 'Mobile browser approved.';
      else if (approval) announcement = 'Mobile access ended.';
      if (next.state === 'none' && approval && approval.state !== 'none' &&
          document.activeElement?.closest('.mobile-approval')) onclosed();
    }
    approval = next;
  }

  async function refresh() {
    if (busy) return;
    busy = true;
    try { project(await connectorOperator.mobileApproval(token, lifetime.signal)); error = ''; }
    catch (failure) { if (!lifetime.signal.aborted) error = connectorError(failure); }
    finally { busy = false; }
  }

  async function decide(approve: boolean) {
    if (busy || !approval?.code) return;
    const code = approval.code;
    busy = true;
    try { project(await connectorOperator.decideMobileApproval(token, code, approve, lifetime.signal)); error = ''; }
    catch (failure) { if (!lifetime.signal.aborted) error = connectorError(failure); }
    finally { busy = false; }
  }
</script>

<span class="sr-only" aria-live="polite">{announcement}</span>
{#if approval && approval.state !== 'none'}
<section class="mobile-approval" aria-label="Mobile access">
  <h2>Mobile access</h2>
  {#if approval?.state === 'pending'}
    <p>Match this code with the request on your mobile browser before approving.</p>
    <p class="code">{approval.code}</p>
    <p class="muted">Approval allows this browser to start installed connectors for eight hours or until {brand.name} restarts.</p>
    <div class="actions">
      <button class="studio-btn" disabled={busy} onclick={() => void decide(false)}>Decline</button>
      <button class="studio-btn primary" disabled={busy} onclick={() => void decide(true)}>Approve mobile access</button>
    </div>
  {:else if approval?.state === 'approved'}
    <p>Mobile browser approved · {approval.code}</p>
    <button class="studio-btn" disabled={busy} onclick={() => void decide(false)}>Revoke mobile access</button>
  {/if}
  {#if error}<p role="alert" class="form-error">{error}</p>{/if}
</section>
{/if}

<style>
  .mobile-approval { display: grid; gap: var(--ds-space-3); padding: var(--ds-space-4); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); }
  h2 { font-weight: var(--ds-weight-semibold); }
  .code { font-family: var(--ds-font-mono, monospace); font-weight: var(--ds-weight-semibold); font-size: 1.25rem; overflow-wrap: anywhere; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--ds-space-2); }
  .mobile-approval > button { justify-self: start; }
</style>
