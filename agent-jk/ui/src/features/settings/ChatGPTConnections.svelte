<script lang="ts">
  import { onMount } from 'svelte';
 import { Cloud, RefreshCw } from '@lucide/svelte';
  import { ApiError, chatGPTAccounts, refreshProviderModels, type ChatGPTAccount, type ChatGPTAuthorizationStart } from '../../shared/api/client';
  import ChatGPTAuthorization from './ChatGPTAuthorization.svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  let { query = '', adding = false, oncloseAdd, onavailability, onchanged }: {
    query?: string; adding?: boolean; oncloseAdd: () => void; onavailability: (available: boolean) => void; onchanged: () => void;
  } = $props();
  let accounts = $state<ChatGPTAccount[]>([]);
  let available = $state(false);
  let needsToken = $state(false);
  let token = $state('');
  let error = $state('');
  let busy = $state('');
  let editor = $state<{account: ChatGPTAccount; mode: ChatGPTAuthorizationStart['mode']}>();
  let disconnecting = $state<ChatGPTAccount>();
  let alive = true;
  let sequence = 0;
  const filtered = $derived(accounts.filter(a => a.label.toLowerCase().includes(query.trim().toLowerCase())));
  const states: Record<ChatGPTAccount['state'], string> = {
    connected: 'Connected', disabled: 'Disabled', plan_disabled: 'Plan permission needed', reauthorization_required: 'Sign-in required',
    temporarily_unavailable: 'Temporarily unavailable', quota_paused: 'Usage paused', disconnected: 'Signed out', revocation_unconfirmed: 'Signed out · revocation unconfirmed',
  };
  onMount(() => { void load(); const interval=setInterval(() => { if (available && !busy && !editor && !disconnecting && !adding) void load(); },5000); return () => { clearInterval(interval);alive = false; sequence++; }; });
  async function load() {
    const current = ++sequence;
    try {
      const status = await chatGPTAccounts.status(token);
      if (!alive || current !== sequence) return;
      available = status.available;
      accounts = status.accounts;
      needsToken = false; error = '';
      onavailability(available);
    } catch (err) {
      if (!alive || current !== sequence) return;
      needsToken = err instanceof ApiError && err.status === 401;
      available = false;
      onavailability(false);
      if (needsToken) error = 'An operator token is required to manage accounts.';
    }
  }
  async function refresh(account: ChatGPTAccount) {
    busy = account.id; error = '';
    try {
      const result = await refreshProviderModels(account.provider);
      const message = result.ok ? '' : result.message;
      window.dispatchEvent(new Event('karta:models-refreshed'));
      await load();error=message;onchanged();
    } catch { error = 'Could not refresh ChatGPT models.'; }
    finally { busy = ''; }
  }
  async function connected(account: ChatGPTAccount) {
    editor = undefined; oncloseAdd();
    await load();
    if (account.enabled) await refresh(account);
    onchanged();
  }
  async function toggle(account: ChatGPTAccount) {
    busy = account.id; error = '';
    try { await chatGPTAccounts.enable(token, account, !account.enabled); await load(); onchanged(); window.dispatchEvent(new Event('karta:models-refreshed')); if (!account.enabled) await refresh(account); }
    catch (err) { await load(); error = err instanceof Error ? err.message : 'Account update failed.'; }
    finally { busy = ''; }
  }
  async function disconnect(account: ChatGPTAccount) {
    busy = account.id; error = '';
    try { await chatGPTAccounts.disconnect(token, account); disconnecting = undefined; await load(); onchanged(); window.dispatchEvent(new Event('karta:models-refreshed')); }
    catch (err) { disconnecting=undefined;await load();error=err instanceof Error ? err.message : 'Account disconnect failed.'; }
    finally { busy = ''; }
  }
</script>

{#if needsToken}
  <div class="operator-access"><p>ChatGPT connections require the host operator token.</p><label>Operator token<input type="password" bind:value={token} autocomplete="off" /></label><button class="secondary" onclick={() => void load()}>Unlock account management</button></div>
{/if}
{#if available && filtered.length}
  <div class="account-grid">
    {#each filtered as account (account.id)}
      <article class="account-card" aria-label={account.label}>
        <div class="identity"><span class="icon"><Cloud size={23} strokeWidth={1.6} /></span><div><h3>{account.label}</h3><small>ChatGPT · Cloud</small></div></div>
        <div class="body">
          <small>{states[account.state]}</small>
          <div class="actions">
            {#if account.state === 'plan_disabled'}<button class="studio-btn" disabled={!!busy} onclick={() => editor = {account, mode:'enable_plan'}}>Enable plan</button>
            {:else if ['disconnected','revocation_unconfirmed','reauthorization_required'].includes(account.state)}<button class="studio-btn" disabled={!!busy} onclick={() => editor = {account, mode:'reauthorize'}}>Reconnect</button>
            {:else}
              <button class="studio-btn" disabled={!!busy} onclick={() => void toggle(account)}>{account.enabled ? 'Disable' : account.state === 'quota_paused' ? 'Resume' : 'Enable'}</button>
              <button class="studio-btn" disabled={!!busy} onclick={() => editor = {account, mode:'reauthorize'}}>Reconnect</button>
            {/if}
            {#if account.enabled}<button class="studio-btn" disabled={!!busy} onclick={() => void refresh(account)}><RefreshCw size={14} /> Refresh</button>{/if}
            {#if !['disconnected','revocation_unconfirmed'].includes(account.state)}<button class="studio-btn" disabled={!!busy} onclick={() => disconnecting = account}>Disconnect</button>{/if}
          </div>
          <a href="https://chatgpt.com/#settings/Usage" target="_blank" rel="noopener noreferrer">Manage ChatGPT usage</a>
        </div>
      </article>
    {/each}
  </div>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

{#if adding || editor}
  <ChatGPTAuthorization account={editor?.account} mode={editor?.mode ?? 'register'} {token} onclose={() => { editor = undefined; oncloseAdd(); void load(); }} onconnected={(a) => void connected(a)} />
{/if}
{#if disconnecting}
  <Modal label="Disconnect ChatGPT" kind="dialog" compact onclose={() => { if (!busy) disconnecting = undefined; }}>
    <div class="confirmation"><h3>Disconnect {disconnecting.label}?</h3><p>New requests stop, and local credentials are removed. You can reconnect this account later.</p><div class="actions"><button class="secondary" disabled={!!busy} onclick={() => disconnecting = undefined}>Cancel</button><button class="danger" disabled={!!busy} onclick={() => disconnecting && void disconnect(disconnecting)}>{busy ? 'Disconnecting…' : 'Disconnect'}</button></div></div>
  </Modal>
{/if}
<style>
  .account-grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,300px),1fr)); gap:16px; margin-top:16px; }
  .account-card { min-width:0; display:flex; flex-direction:column; border:1px solid var(--ds-color-border); border-radius:var(--ds-radius-control); overflow:hidden; background:var(--ds-color-surface); }
  .identity { display:flex; align-items:center; gap:12px; padding:16px 12px; min-height:76px; background:var(--ds-color-work-background); }
  .icon { display:grid; place-items:center; flex:none; width:42px; height:42px; border-radius:var(--ds-radius-control); color:var(--ds-color-muted); background:var(--ds-color-surface); }
  h3 { margin:0 0 3px; font-size:var(--ds-font-control); font-weight:var(--ds-weight-semibold); overflow-wrap:anywhere; }
  small { color:var(--ds-color-muted); font-size:var(--ds-font-caption); }
  .body { display:grid; gap:10px; padding:12px; }
  .actions { display:flex; flex-wrap:wrap; align-items:center; gap:5px; }
  a { color:var(--ds-color-accent-text); font-size:var(--ds-font-caption); }
  .operator-access,.confirmation { display:grid; gap:var(--ds-space-3); padding:var(--ds-space-4); }
  .operator-access label { display:grid; gap:var(--ds-space-1); }
  .confirmation .actions { justify-content:flex-end; }
  .error { color:var(--ds-color-danger-text); }
  @media(max-width:800px) { .actions button { min-height:44px; } }
</style>
