<script lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { onDestroy, tick } from 'svelte';
  import { Play } from '@lucide/svelte';
  import { connectorOperator, ConnectorOperatorError, listAgentsWithErrors, type AgentEntry, type ConnectorAccount } from '../../shared/api/client';
  import { connectorError } from './connector-labels';

  let { account, token, disabled, activateConnector = connectorOperator.activate, persistent = true, onbusy, onenabled, onunauthorized }: {
    account: Pick<ConnectorAccount, 'id' | 'enabled' | 'activation' | 'resume'>; token: string; disabled: boolean;
    activateConnector?: typeof connectorOperator.activate; persistent?: boolean;
    onbusy: (value: boolean) => void; onenabled: () => void; onunauthorized: () => void;
  } = $props();
  let open = $state(false);
  let loading = $state(false);
  let starting = $state(false);
  let agents = $state<AgentEntry[]>([]);
  let agent = $state('');
  let scope = $state('local');
  let automaticStart = $state(true);
  let error = $state('');
  let picker = $state<HTMLSelectElement>();
  let button = $state<HTMLButtonElement>();
  const lifetime = new AbortController();
  onDestroy(() => { lifetime.abort(); onbusy(false); });

  async function configure() {
    open = true;
    error = '';
    loading = true;
    const result = await listAgentsWithErrors();
    if (lifetime.signal.aborted) return;
    loading = false;
    if (result.unavailable) {
      error = 'Could not load agents. Try again.';
      return;
    }
    agents = result.agents.filter((item) => item.type === 'ward' &&
      (!item.tools || item.tools.includes('karta_connector_action')));
    if (account.resume && agents.some(item => item.name === account.resume?.agent)) { agent = account.resume.agent; scope = account.resume.scope; automaticStart = account.resume.automatic_start; }
    else if (agents.length === 1) agent = agents[0].name;
    await tick();
    picker?.focus();
  }

  async function cancel() {
    open = false;
    await tick();
    button?.focus();
  }

  async function activate(event: SubmitEvent) {
    event.preventDefault();
    if (!agent || !scope.trim() || starting || disabled) return;
    starting = true;
    onbusy(true);
    error = '';
    try {
      await activateConnector(token, account.id, { agent, scope: scope.trim(), ...(persistent ? { automatic_start: automaticStart && account.activation?.automatic_start_supported !== false } : {}) }, lifetime.signal);
      if (!lifetime.signal.aborted) {
        open = false;
        onenabled();
      }
    } catch (failure) {
      if (!lifetime.signal.aborted) {
        error = connectorError(failure);
        if (failure instanceof ConnectorOperatorError && (failure.status === 401 || failure.code === 'mobile_access_required')) onunauthorized();
      }
    } finally {
      if (!lifetime.signal.aborted) {
        starting = false;
        onbusy(false);
      }
    }
  }
</script>

<section class="activation" aria-label="Connector activation">
  {#if !open}
    <div class="activation-summary">
      <p class="muted">{account.enabled ? 'Start the installed worker to make its actions available.' : 'Enable this connector to start its worker and grant its actions to an agent.'}</p>
      <button type="button" class="studio-btn primary" bind:this={button} disabled={disabled} onclick={() => void configure()}>
        <Play size={15} aria-hidden="true" /> Enable connector
      </button>
    </div>
  {:else}
    <form class="activation-form" onsubmit={activate} aria-busy={loading || starting}>
      <h4>Enable connector</h4>
      <p>The installed code runs on the {brand.name} host as its local user. Only enable code you trust.</p>
      {#if !account.activation?.integrity_recorded}
        <p class="muted">This package was imported before file integrity was recorded. You are approving its currently installed files.</p>
      {/if}
      {#if loading}<p role="status" class="muted">Loading agents…</p>
      {:else if !agents.length && !error}<p class="muted">Create a ward agent with connector action access first.</p>
      {:else if agents.length}
        <div class="field">
          <label for={"connector-activation-agent-" + account.id}>Agent</label>
          <select id={"connector-activation-agent-" + account.id} bind:this={picker} bind:value={agent} required disabled={starting}>
            <option value="" disabled>Choose an agent</option>
            {#each agents as item (item.name)}<option value={item.name}>{item.display_name || item.name}</option>{/each}
          </select>
        </div>
        <label>Action scope
          <input bind:value={scope} required maxlength="128" pattern={'[A-Za-z0-9][A-Za-z0-9._\\-]{0,127}'} disabled={starting} />
        </label>
        {#if persistent && account.activation?.automatic_start_supported !== false}<label class="startup-check"><input type="checkbox" bind:checked={automaticStart} disabled={starting} /> Start automatically when {brand.name} opens</label>{/if}
        <div class="grants">
          <h4>Actions to grant</h4>
          <ul>{#each account.activation?.actions ?? [] as action}<li>{action.name} v{action.version}</li>{/each}</ul>
        </div>
      {/if}
      {#if error}<p class="form-error" role="alert">{error}</p>{/if}
      <footer>
        <button type="button" class="studio-btn" disabled={starting} onclick={() => void cancel()}>Cancel</button>
        <button class="studio-btn primary" type="submit" disabled={disabled || loading || starting || !agent || !agents.length}>
          {starting ? 'Starting worker…' : 'Enable and start'}
        </button>
      </footer>
    </form>
  {/if}
</section>

<style>
  .activation { min-inline-size: 0; }
  .activation-summary { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ds-space-3); justify-content: space-between; }
  .activation-summary p { flex: 1; min-width: min(100%, 12rem); }
  .activation-form, .grants { display: grid; gap: var(--ds-space-3); }
  .activation-form { max-width: 36rem; padding: var(--ds-space-4); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); }
  h4 { font-weight: var(--ds-weight-semibold); }
  .startup-check { display: flex; align-items: center; gap: var(--ds-space-2); }
  .startup-check input { inline-size: 1rem; min-height: auto; }
  .field { display: grid; gap: var(--ds-space-2); }
  .grants ul { margin: 0; padding-inline-start: var(--ds-space-4); }
  input, select { background: var(--ds-color-field); }
  footer { display: flex; gap: var(--ds-space-2); flex-wrap: wrap; justify-content: flex-end; }
</style>
