<script lang="ts">
  import Modal from '../../shared/ui/Modal.svelte';
  import { ApiError, chatGPTAccounts, type ChatGPTAccount, type ChatGPTAuthorizationAttempt, type ChatGPTAuthorizationStart } from '../../shared/api/client';
  let { account, mode = 'register', token = '', onclose, onconnected }: {
    account?: ChatGPTAccount;
    mode?: ChatGPTAuthorizationStart['mode'];
    token?: string;
    onclose: () => void;
    onconnected: (account: ChatGPTAccount) => void;
  } = $props();
  let providerName = $state('chatgpt');
  let operatorToken = $state('');
 const credential = $derived(operatorToken || token);
  let needsToken = $state(false);
  let attempt = $state<ChatGPTAuthorizationAttempt>();
  let busy = $state(false);
  let error = $state('');
  let timer: ReturnType<typeof setTimeout> | undefined;
  let alive = true;
  const waiting = $derived(attempt?.state === 'waiting_for_browser');
  const action = $derived(mode === 'enable_plan' ? 'Enable ChatGPT plan' : mode === 'reauthorize' ? 'Reconnect ChatGPT' : 'Continue with ChatGPT');

  $effect(() => () => {
    alive = false;
    clearTimeout(timer);
    if (attempt?.state === 'waiting_for_browser') void chatGPTAccounts.cancel(credential, attempt.id).catch(() => {});
  });
  function showError(err: unknown) {
    needsToken = err instanceof ApiError && err.status === 401;
    error = needsToken ? 'Enter the host operator token to continue.' : err instanceof ApiError && err.status === 409 ? 'The account changed. Close this dialog and reconnect using its latest status.' : err instanceof Error ? err.message : 'ChatGPT authorization could not be completed.';
  }
  async function begin(event: SubmitEvent) {
    event.preventDefault();
    if (busy || waiting) return;
    busy = true; error = ''; attempt = undefined;
    try {
      const body: ChatGPTAuthorizationStart = account ? { mode, account_id: account.id, expected_generation: account.generation } : { mode: 'register', provider_name: providerName.trim() };
      const result = await chatGPTAccounts.begin(credential, body);
      if (!alive) { await chatGPTAccounts.cancel(credential, result.id).catch(() => {}); return; }
      attempt = result;
      schedule();
    } catch (err) { if (alive) showError(err); }
    finally { busy = false; }
  }
  function schedule() { clearTimeout(timer); timer = setTimeout(() => void poll(), 900); }
  async function poll() {
    const id = attempt?.id;
    if (!id || !alive) return;
 if (attempt && Date.parse(attempt.expires_at) <= Date.now()) { attempt = {...attempt,state:'expired'};error='Sign-in expired. Please start again.';return; }
    try {
      const result = await chatGPTAccounts.poll(credential, id);
      if (!alive || attempt?.id !== id) return;
      attempt = result;
      if (result.state === 'waiting_for_browser') schedule();
      else if (result.account) onconnected(result.account);
      else error = result.state === 'denied' ? 'Permission was declined. You can try again when ready.' : result.state === 'expired' ? 'Sign-in expired. Please start again.' : result.state === 'canceled' ? 'Sign-in canceled.' : 'Sign-in could not be verified or saved. Try again.';
    } catch (err) { if (alive) { showError(err); if (waiting) schedule(); } }
  }
  async function close() {
    if (busy) return;
    clearTimeout(timer);
    if (waiting && attempt) {
      busy = true;
      try { await chatGPTAccounts.cancel(credential, attempt.id); attempt = undefined; }
      catch (err) { showError(err); schedule(); return; }
      finally { busy = false; }
    }
    onclose();
  }
</script>

<Modal label={action} kind="dialog" compact onclose={() => void close()}>
  <form class="account-dialog" onsubmit={begin}>
    <header><h3>{action}</h3><p>Authorize on the computer running Botworks. Your ChatGPT credentials stay in its protected keyring.</p></header>
    {#if waiting}
      <div class="waiting" role="status"><strong>Waiting for ChatGPT</strong><span>Finish sign-in and consent in your system browser, then return here.</span></div>
    {:else}
      {#if !account}<label>Connection name<input bind:value={providerName} required pattern={'[a-z0-9][a-z0-9-]{0,63}'} autocomplete="off" /></label>{/if}
      {#if needsToken}<label>Operator token<input type="password" bind:value={operatorToken} autocomplete="off" required /></label>{/if}
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <footer>
      <button type="button" class="secondary" disabled={busy} onclick={() => void close()}>Cancel</button>
      {#if !waiting}<button class="primary" type="submit" disabled={busy}>{busy ? 'Opening browser…' : action}</button>{/if}
    </footer>
  </form>
</Modal>
<style>
  .account-dialog { display:grid; gap:var(--ds-space-4); padding:var(--ds-space-6); max-height:90dvh; overflow:auto; }
  h3 { margin:0 0 var(--ds-space-2); font-size:var(--ds-font-dialog); font-weight:var(--ds-weight-heading); }
  p, .waiting span { margin:0; color:var(--ds-color-muted); }
  label { display:grid; gap:var(--ds-space-1); }
  input { min-width:0; width:100%; }
  .waiting { display:grid; gap:var(--ds-space-2); padding:var(--ds-space-4); border:1px solid var(--ds-color-border); border-radius:var(--ds-radius-control); background:var(--ds-color-surface); }
  footer { display:flex; flex-wrap:wrap; justify-content:flex-end; gap:var(--ds-space-2); }
  .error { color:var(--ds-color-danger-text); }
</style>
