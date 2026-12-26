<script lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { onDestroy, onMount, tick } from 'svelte';
  import { connectorOperator, ConnectorOperatorError, listAgentsWithErrors, type AgentEntry, type ConnectorInventory, type ConnectorVersions, type ConnectorPackageReview } from '../../shared/api/client';
  import { activationBlocker, connectorError } from './connector-labels';

  let { token, source, inventory, oncancel, onadded }: {
    token: string;
    source: 'git' | 'zip'; inventory?: ConnectorInventory;
    oncancel: () => void;
    onadded: (id: string, activationResult?: ConnectorPackageReview['activation_result'], notice?: string) => void;
  } = $props();
  let url = $state('');
  let archive = $state<File>();
  const maxArchiveBytes = 18 * 1024 * 1024;
  let review = $state<ConnectorPackageReview>();
  let reviewing = $state(false);
  let installing = $state(false);
  let error = $state('');
  let autoEnable = $state(true);
  let automaticStart = $state(true);
  let versions = $state<ConnectorVersions>();
  const existing = $derived(inventory?.apps.find(app=>app.id===review?.id));
  const canReplace = $derived(!existing || (!!versions?.can_replace && !!versions.current_revision && versions.current_revision!==review?.commit));
  let agents = $state<AgentEntry[]>([]);
  let agentsLoading = $state(false);
  let agentError = $state(false);
  let agent = $state('');
  let scope = $state('local');
  const canInstall = $derived(canReplace && (!review?.activation || !autoEnable || (!agentsLoading && !!agent && /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/.test(scope.trim()))));
  let approvalHeading = $state<HTMLHeadingElement>();
  let sourceInput = $state<HTMLInputElement>();
  const lifetime = new AbortController();
  onMount(() => { sourceInput?.focus(); });
  onDestroy(() => lifetime.abort());

  function clearReview() {
    review = undefined;
    versions=undefined;
    autoEnable = true; automaticStart = true; agents = []; agent = ''; scope = 'local'; agentError = false;
    error = '';
  }

  async function editSource() {
    clearReview();
    await tick();
    sourceInput?.focus();
  }

  async function inspect(event: SubmitEvent) {
    event.preventDefault();
    if (reviewing || installing) return;
    clearReview();
    if (source === 'zip' && !archive) return;
    if (source === 'zip' && archive && archive.size > maxArchiveBytes) {
      error = 'Choose a ZIP file no larger than 18 MiB.';
      return;
    }
    reviewing = true;
    try {
      const value = source === 'zip' && archive
        ? await connectorOperator.reviewArchive(token, archive, lifetime.signal)
        : await connectorOperator.reviewPackage(token, url, lifetime.signal);
      if (lifetime.signal.aborted) return;
      review = value;
      await tick();
      approvalHeading?.focus();
      if (inventory?.apps.some(app=>app.id===value.id)) versions=await connectorOperator.versions(token,value.id,lifetime.signal);
      if (value.activation) await loadAgents();
    } catch (failure) {
      if (!lifetime.signal.aborted) error = connectorError(failure);
    } finally {
      reviewing = false;
    }
  }

  async function loadAgents() {
    agentsLoading = true;
    const result = await listAgentsWithErrors();
    if (lifetime.signal.aborted) return;
    agentsLoading = false;
    agentError = !!result.unavailable;
    agents = result.agents.filter((item) => item.type === 'ward' && (!item.tools || item.tools.includes('karta_connector_action')));
    if (agents.length === 1) agent = agents[0].name;
  }

  async function add() {
    if (!review || reviewing || installing || !canInstall) return;
    installing = true;
    error = '';
    try {
      const activation = review.activation && autoEnable ? { agent, scope: scope.trim(), automatic_start: automaticStart && review.activation.automatic_start_supported !== false } : undefined;
      const installed = await connectorOperator.installPackage(token, review, lifetime.signal, activation, existing ? versions?.current_revision : undefined);
      if (!lifetime.signal.aborted) onadded(installed.id, installed.activation_result, installed.activation_error_code ? connectorError(new ConnectorOperatorError(409, installed.activation_error_code)) : undefined);
    } catch (failure) {
      if (!lifetime.signal.aborted) {
        error = connectorError(failure);
        try {
          const inventory = await connectorOperator.inventory(token, lifetime.signal);
          const existing = inventory.apps.find(app => app.id === review?.id);
          if (existing?.approved_source?.revision === review.commit && existing.approved_source.kind === (review.git_url ? 'git' : 'zip') && existing.approved_source.git_url === review.git_url) {
            onadded(existing.id, undefined, 'The reviewed connector is installed. Its current status is shown below.');
          } else if (existing) error = 'A connector with this ID is already installed. Review its source before retrying.';
        } catch { /* Retain the original failure and exact review for explicit recovery. */ }
      }
    } finally {
      installing = false;
    }
  }
</script>

<section class="studio-card import-panel" aria-label="Add connector" aria-busy={reviewing || installing}>
  <header>
    <h2>{review ? 'Review connector' : source === 'git' ? 'Add from Git' : 'Add from a ZIP file'}</h2>
  </header>
  <form onsubmit={inspect} hidden={!!review}>
    {#if source === 'git'}
      <label>Git URL
        <input type="url" required maxlength="2048" placeholder="https://github.com/your-team/your-connector"
          bind:this={sourceInput} bind:value={url} oninput={clearReview} disabled={reviewing}
          aria-describedby="connector-source-hint" autocomplete="off" spellcheck="false" />
      </label>
      <p id="connector-source-hint" class="muted hint">Use an HTTPS Git repository containing a <code>connector.json</code> manifest at its root.</p>
    {:else}
      <label>Connector ZIP
        <input type="file" accept=".zip,application/zip" required bind:this={sourceInput}
          aria-describedby="connector-source-hint"
          onchange={(event) => { archive = event.currentTarget.files?.[0]; clearReview(); }}
          disabled={reviewing} />
      </label>
      <p id="connector-source-hint" class="muted hint">Choose a ZIP up to 18 MiB with <code>connector.json</code> at its root. Your original file stays unchanged.</p>
    {/if}
    <footer>
      <button type="button" class="studio-btn" onclick={oncancel}>Cancel</button>
      <button type="submit" class="studio-btn primary" disabled={reviewing}>{reviewing ? 'Checking package…' : 'Review connector'}</button>
    </footer>
  </form>
  {#if review}
    <div class="review">
      <h3 tabindex="-1" bind:this={approvalHeading}>{review.label}</h3>
      {#if review.ux}<p>{review.ux.summary}</p>{/if}
      {#if review.declared_actions?.length}<div class="review-group"><h4>Actions and effects</h4><ul>{#each review.declared_actions as action (action.operation.name + ':' + action.operation.version)}<li><strong>{review.ux?.actions?.find(item => item.operation.name === action.operation.name && item.operation.version === action.operation.version)?.label ?? action.operation.name}</strong> · {action.effect === 'write' ? 'External effect' : 'Read'} <span class="muted">({action.operation.name} v{action.operation.version})</span></li>{/each}</ul></div>{/if}
      {#if review.readme_included}<p class="muted">Includes a usage guide</p>{/if}
      <dl>
        <div class="full"><dt>Source</dt><dd>{review.git_url ?? archive?.name}</dd></div>
        <div><dt>Version</dt><dd>{review.version}</dd></div>
        <div><dt>Runtime</dt><dd>{review.runtime}</dd></div>
        <div class="full"><dt>Entrypoint</dt><dd><code>{review.entrypoint}</code></dd></div>
        <div class="full"><dt>{review.git_url ? 'Git commit' : 'ZIP SHA-256'}</dt><dd><code>{review.commit}</code></dd></div>
      </dl>
      {#if review.event_types.length || review.job_kinds.length}
        <div class="review-group"><h4>Declared capabilities</h4><p>{[...review.event_types, ...review.job_kinds].join(', ')}</p></div>
      {/if}
      {#if review.fields.length}
        <div class="review-group"><h4>Setup fields</h4><p>{review.fields.map((field) => field.label).join(', ')}</p></div>
      {/if}
      {#if existing}
        <div class="start-options"><h4>Replace installed version</h4>{#if canReplace}<p>Replace {versions?.current_revision} with the reviewed revision. The previous approved files are retained for rollback. The connector must have compatible setup and declared actions.</p>{:else}<p class="form-error">{versions?.current_revision === review.commit ? 'This revision is already installed.' : 'Stop and drain the current managed connector before replacing its compatible package.'}</p>{/if}</div>
      {/if}
      {#if review.activation}
        <section class="start-options" aria-label="Start after installation">
          <label class="check-label"><input type="checkbox" bind:checked={autoEnable} disabled={installing} /> Enable after installation</label>
          {#if autoEnable}
            {#if review.activation.automatic_start_supported !== false}<label class="check-label"><input type="checkbox" bind:checked={automaticStart} disabled={installing} /> Start automatically when {brand.name} opens</label>{/if}
            <p class="muted hint">{brand.name} runs this package on your computer and grants its declared read actions to the selected agent.</p>
            {#if agentsLoading}<p role="status" class="muted">Loading agents…</p>
            {:else if agentError}<p class="form-error">Could not load agents.</p><button type="button" class="studio-btn" onclick={() => void loadAgents()}>Retry</button>
            {:else if !agents.length}<p class="muted">Create a ward agent with connector action access, or install with activation off.</p>
            {:else}
              <div class="agent-field"><label for="install-connector-agent">Agent</label><select id="install-connector-agent" bind:value={agent} disabled={installing}><option value="" disabled>Choose an agent</option>{#each agents as item (item.name)}<option value={item.name}>{item.display_name || item.name}</option>{/each}</select></div>
              <label>Action scope<input bind:value={scope} maxlength="128" disabled={installing} /></label>
            {/if}
            <div class="review-group"><h4>Actions to grant</h4><p>{review.activation.actions.map(action => `${action.name} v${action.version}`).join(', ')}</p></div>
          {/if}
        </section>
      {:else}
        <p class="muted hint">{activationBlocker(review.activation_unavailable_reason)}</p>
      {/if}
      <footer>
        <button type="button" class="studio-btn" onclick={() => void editSource()} disabled={installing}>Edit source</button>
        <button type="button" class="studio-btn" onclick={oncancel} disabled={installing}>Cancel</button>
        <button class="studio-btn primary" type="button" onclick={() => void add()} disabled={installing || reviewing || !canInstall}>{installing ? 'Installing…' : existing ? (review.activation && autoEnable ? 'Update and enable' : 'Update connector') : review.activation && autoEnable ? 'Install and enable' : 'Add reviewed connector'}</button>
      </footer>
    </div>
  {/if}
  {#if error}<p class="form-error" role="alert">{error}</p>{/if}
</section>

<style>
  .import-panel, form, .review { display: grid; gap: var(--ds-space-4); min-inline-size: 0; overflow-wrap: anywhere; }
  .import-panel { width: min(100%, 38rem); padding: var(--ds-space-6); }
  form[hidden] { display: none; }
  header h2 { font-size: var(--ds-font-dialog); font-weight: var(--ds-weight-semibold); }
  label { font-weight: var(--ds-weight-medium); }
  input { background: var(--ds-color-field); font-weight: 400; border-radius: var(--ds-radius-control); }
  input[type="file"] { padding: var(--ds-space-2); min-width: 0; }
  input::file-selector-button {
    color: var(--ds-color-text); background: var(--ds-color-surface);
    border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control);
    padding: var(--ds-space-2) var(--ds-space-3); margin-inline-end: var(--ds-space-3); font: inherit; cursor: pointer;
  }
  .hint { font-size: var(--ds-font-nav); line-height: 1.5; }
  form .hint { margin-block-start: calc(-1 * var(--ds-space-2)); }
  footer { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--ds-space-2); padding-block-start: var(--ds-space-3); border-block-start: 1px solid var(--ds-color-border); }
  .review h3 { font-size: var(--ds-font-control); font-weight: var(--ds-weight-semibold); }
  dl { margin: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--ds-space-3); }
  dl div { min-inline-size: 0; display: grid; gap: var(--ds-space-1); }
  dl .full { grid-column: 1 / -1; }
  dt, .review-group h4 { font-size: var(--ds-font-caption); color: var(--ds-color-muted); font-weight: var(--ds-weight-medium); margin: 0; }
  dd { margin: 0; font-size: var(--ds-font-nav); }
  .review-group { display: grid; gap: var(--ds-space-1); }
  .review-group p { font-size: var(--ds-font-nav); }
  .start-options { display: grid; gap: var(--ds-space-3); padding-block-start: var(--ds-space-4); border-block-start: 1px solid var(--ds-color-border); }
  .agent-field { display: grid; gap: var(--ds-space-1); }
  .check-label { display: flex; align-items: center; gap: var(--ds-space-2); }
  .check-label input { width: auto; min-height: 0; }
  @media (max-width: 480px) { .import-panel { padding: var(--ds-space-4); } }
</style>
