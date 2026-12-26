<script lang="ts">
  import { Cloud, HardDrive, Server, Pencil, RefreshCw, Info } from '@lucide/svelte';
  import type { Provider } from '../../shared/api/client';

  let { provider, modelSummary, busy = false, actionsDisabled = false, failure = '', outcome = '', onview, onedit, onrefresh }: {
    provider: Provider;
    modelSummary: string;
    busy?: boolean;
    actionsDisabled?: boolean;
    failure?: string;
    outcome?: string;
    onview: () => void;
    onedit: () => void;
    onrefresh: () => void;
  } = $props();

  const Icon = $derived(provider.locality === 'local' ? HardDrive : provider.locality === 'cloud' ? Cloud : Server);
  const credential = $derived(provider.credential === 'none' ? 'No credential' :
    provider.credential_status === 'ready' ? 'Credential set' :
    provider.credential_status === 'unavailable' ? 'Keyring unavailable' : 'Credential missing');
  const credentialWarning = $derived(provider.credential !== 'none' && provider.credential_status !== 'ready');
</script>

<article class="provider-card" aria-label={provider.name}>
  <div class="identity">
    <span class="provider-icon"><Icon size={23} strokeWidth={1.6} aria-hidden="true" /></span>
    <div class="identity-text">
      <h3>{provider.name}</h3>
      <small>{provider.origin === 'config' ? 'config.yaml' : 'Managed'} · {provider.locality === 'local' ? 'Local' : provider.locality === 'cloud' ? 'Cloud' : 'Compatible'}</small>
    </div>
  </div>
  <div class="provider-card-body">
    <div class="facts">
      <span class:warning={credentialWarning}>{credential}</span>
      <span>{modelSummary}</span>
    </div>
    {#if failure}<p class="failure" role="alert">{failure}</p>{:else if outcome}<p class="outcome" role="status">{outcome}</p>{/if}
    <div class="actions">
      {#if provider.origin === 'file'}
        <button id={`provider-edit-${provider.name}`} class="studio-btn" aria-label={`Edit ${provider.name}`} disabled={busy || actionsDisabled} onclick={onedit}><Pencil size={14} aria-hidden="true" /> Edit</button>
      {/if}
      <button class="studio-btn" aria-label={`View ${provider.name}`} onclick={onview}><Info size={14} aria-hidden="true" /> View</button>
      <button class="studio-btn refresh" aria-label={`Refresh models for ${provider.name}`} disabled={busy || actionsDisabled} onclick={onrefresh}><RefreshCw size={14} aria-hidden="true" /> {busy ? 'Refreshing…' : 'Refresh'}</button>
    </div>
  </div>
</article>

<style>
  .provider-card { min-width: 0; display: flex; flex-direction: column; border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); overflow: hidden; background: var(--ds-color-surface); }
  .identity { display: flex; align-items: center; gap: 12px; min-width: 0; padding: 16px 12px; min-height: 76px; background: var(--ds-color-work-background); }
  .provider-icon { display: grid; place-items: center; flex: none; width: 42px; height: 42px; border-radius: var(--ds-radius-control); background: var(--ds-color-surface); color: var(--ds-color-muted); }
  .identity-text { min-width: 0; }
  h3 { font-size: var(--ds-font-control); font-weight: var(--ds-weight-semibold); margin: 0 0 3px; overflow-wrap: anywhere; }
  small { font-size: var(--ds-font-caption); color: var(--ds-color-muted); overflow-wrap: anywhere; }
  .provider-card-body { flex: 1; display: flex; flex-direction: column; gap: 10px; min-width: 0; padding: 12px; }
  .facts { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 6px; font-size: var(--ds-font-caption); color: var(--ds-color-muted); }
  .warning, .failure { color: var(--ds-color-danger-text); }
  .outcome { font-size:var(--ds-font-caption); color:var(--ds-color-muted); margin:0; }
  .failure { font-size: var(--ds-font-caption); margin: 0; overflow-wrap: anywhere; }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: 5px; margin-top: auto; }
  .actions button { min-width: 0; }
  .refresh { margin-inline-start: auto; }
  @media(max-width: 800px), (max-width: 1000px) and (max-height: 500px) { .actions button { min-height: 44px; } }
</style>
