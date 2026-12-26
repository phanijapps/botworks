<script lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { onMount, tick } from 'svelte';
  import { Activity, Cable, Calendar, ChevronDown, Database, FileArchive, FileText, GitBranch, Mail, MessageCircle, Plus, RefreshCw, Webhook } from '@lucide/svelte';
  import { connectorOperator, ConnectorOperatorError, waitForConnectorDesktopSession, type ConnectorInventory, type ConnectorSetupScope } from '../../shared/api/client';
  import { isConnectorOperatorOrigin } from '../../shared/api/connector-origin';
  import { connectionState, connectorError } from './connector-labels';
  import AddConnector from './AddConnector.svelte';
  import ConnectorDetail from './ConnectorDetail.svelte';
  import MobileConnectors from './MobileConnectors.svelte';
  import MobileApproval from './MobileApproval.svelte';
  import ConnectorUsage from './ConnectorUsage.svelte';
  import { selectTabFromKeyboard } from '../../shared/ui/roving';

  let { initialApp = '' }: { initialApp?: string } = $props();
  let initialSelection = false;
  const onLoopback = isConnectorOperatorOrigin(globalThis.location?.origin ?? '');
  let credential = $state('');
  let token = $state('');
  let authorized = $state(false);
  let adding = $state<'git' | 'zip' | null>(null);
  let menuOpen = $state(false);
  let addButton = $state<HTMLButtonElement>();
  let heading = $state<HTMLHeadingElement>();
  let sourceMenu = $state<HTMLDivElement>();
  let menuTop = $state(0);
  let menuRight = $state(0);
  let inventory = $state<ConnectorInventory>();
  let detailTab = $state<'manage' | 'usage' | 'app'>('manage');
  let installNotice = $state('');
  const icons = {connector:Cable,mail:Mail,message:MessageCircle,calendar:Calendar,document:FileText,database:Database,activity:Activity,webhook:Webhook};
  let busy = $state(false);
  let checking = $state(onLoopback);
  let desktop = $state(false);
  let error = $state('');
  let selected = $state<{ scope: ConnectorSetupScope; id: string }>();
  let request: AbortController | undefined;

  const app = $derived(inventory?.apps.find((item) =>
    selected?.scope === 'app' ? item.id === selected.id : item.connections.some((account) => account.id === selected?.id),
  ));
  const account = $derived(selected?.scope === 'connection' ? app?.connections.find((item) => item.id === selected?.id) : undefined);

  onMount(() => {
    if (!onLoopback) return;
    let mounted = true;
    void waitForConnectorDesktopSession().then(async (desktopSession) => {
      if (!mounted || !onLoopback) return;
      desktop = desktopSession;
      await load('', !desktopSession);
      if (mounted) checking = false;
    });
    return () => { mounted = false; request?.abort(); };
  });

  // Refresh observed startup transitions without replacing the selected form.
  $effect(() => {
    const pending = authorized && inventory?.apps.some(app => app.connections.some(connection =>
      connection.resume?.desired_enabled && connection.resume.automatic_start &&
      ['stopped', 'starting', 'retry_wait'].includes(connection.resume.state)));
    if (!pending) return;
    const interval = setInterval(() => { if (!busy && !adding) void load(token, true); }, 1500);
    return () => clearInterval(interval);
  });

  function lock() {
    closeSources();
    menuOpen = false;
    request?.abort();
    credential = '';
    token = '';
    authorized = false;
    adding = null;
    inventory = undefined;
    selected = undefined;
    busy = false;
    error = '';
    installNotice = '';
  }

  async function load(value: string, silent = false, addedId?: string) {
    request?.abort();
    const controller = new AbortController();
    request = controller;
    busy = true;
    error = '';
    try {
      const result = await connectorOperator.inventory(value, controller.signal);
      if (controller.signal.aborted) return;
      token = value;
      authorized = true;
      const previousAppId = app?.id;
      inventory = result;
      if (!initialSelection) {
        initialSelection = true;
        const requested = result.apps.find(item => item.id === initialApp);
        if (requested) selected = requested.connections[0] ? { scope: 'connection', id: requested.connections[0].id } : { scope: 'app', id: requested.id };
      }
      if (selected?.scope === 'app') {
        const single = result.apps.find(item => item.id === selected?.id && item.connections.length === 1);
        if (single) { selected = { scope: 'connection', id: single.connections[0].id }; if (detailTab !== 'usage') detailTab = 'app'; }
      }
      if (detailTab === 'app' && !result.apps.some(item => item.connections.length === 1 && item.connections[0].id === selected?.id)) {
        const parent = result.apps.find(item => item.id === previousAppId);
        if (parent) selected = { scope: 'app', id: parent.id };
        detailTab = 'manage';
      }
      if (addedId) {
        const added = result.apps.find((item) => item.id === addedId);
        if (added) { detailTab = 'manage'; selected = added.connections[0] ? { scope: 'connection', id: added.connections[0].id } : { scope: 'app', id: added.id }; }
      }
      const visible = result.apps.some((item) =>
        selected?.scope === 'app' ? item.id === selected.id : item.connections.some((connection) => connection.id === selected?.id),
      );
      if (!visible) {
        const first = result.apps[0];
        selected = first?.connections[0] ? { scope: 'connection', id: first.connections[0].id } :
          first ? { scope: 'app', id: first.id } : undefined;
      }
    } catch (failure) {
      if (controller.signal.aborted) return;
      if (failure instanceof ConnectorOperatorError && failure.status === 401) lock();
      if (!silent) error = connectorError(failure);
    } finally {
      if (!controller.signal.aborted) busy = false;
    }
  }

  function placeMenu() {
    if (!addButton || !sourceMenu) return;
    const rect = addButton.getBoundingClientRect();
    const { width, height } = sourceMenu.getBoundingClientRect();
    const availableBelow = window.innerHeight - rect.bottom;
    const preferredTop = height + 6 > availableBelow && rect.top > availableBelow
      ? rect.top - height - 6 : rect.bottom + 6;
    menuTop = Math.max(8, Math.min(preferredTop, window.innerHeight - height - 8));
    menuRight = Math.max(8, Math.min(window.innerWidth - rect.right, window.innerWidth - width - 8));
  }

  function openSources(last = false) {
    if (!sourceMenu) return;
    sourceMenu.showPopover();
    placeMenu();
    const choices = sourceMenu.querySelectorAll<HTMLButtonElement>('button');
    choices[last ? choices.length - 1 : 0]?.focus();
  }

  function closeSources(restoreFocus = false) {
    if (sourceMenu?.matches(':popover-open')) sourceMenu.hidePopover();
    if (restoreFocus) addButton?.focus();
  }

  function sourceKeys(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      event.preventDefault();
      closeSources(true);
    } else if (event.key === 'Tab') {
      closeSources(true);
    } else if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
      event.preventDefault();
      const choices = Array.from(sourceMenu?.querySelectorAll<HTMLButtonElement>('button') ?? []);
      if (!choices.length) return;
      const index = choices.indexOf(document.activeElement as HTMLButtonElement);
      const next = event.key === 'Home' ? 0 : event.key === 'End' ? choices.length - 1 :
        (index + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length;
      choices[next]?.focus();
    }
  }

  function chooseSource(source: 'git' | 'zip') {
    closeSources();
    adding = source;
  }

  async function finishImport(id?: string, activationResult?: 'enabled' | 'failed', notice?: string) {
    adding = null;
    if (id) {
      await load(token, false, id);
      installNotice = notice || (activationResult === 'enabled' ? 'Connector installed and enabled.' : activationResult === 'failed' ? 'Connector installed. The worker could not start. Select Enable connector to retry.' : 'Connector installed.');
    }
    await tick();
    addButton?.focus();
  }

  function unlock(event: SubmitEvent) {
    event.preventDefault();
    const value = credential.trim();
    credential = '';
    if (onLoopback && value && !busy) void load(value);
  }
</script>

<svelte:window onresize={() => { if (menuOpen) placeMenu(); }} />
{#if !onLoopback}
  <MobileConnectors />
{:else}
<section class="workspace-page" aria-label="Connectors" aria-busy={busy} onscroll={() => closeSources()}>
  <header class="workspace-page-head">
    <h1 tabindex="-1" bind:this={heading}>Connectors</h1>
    {#if authorized}
      <div class="header-actions">
        {#if token}<button class="studio-btn" type="button" onclick={lock}>Lock connectors</button>{/if}
        <button class="icon-button" type="button" onclick={() => void load(token)} disabled={busy}
          aria-label="Refresh connectors" title="Refresh connectors"><RefreshCw size={16} aria-hidden="true" /></button>
        <button class="studio-btn primary" type="button" bind:this={addButton}
          aria-haspopup="menu" popovertarget="connector-source-menu" aria-controls="connector-source-menu" aria-expanded={menuOpen} disabled={adding !== null}
          onclick={(event) => {
            event.preventDefault();
            if (sourceMenu?.matches(':popover-open')) closeSources(true);
            else openSources();
          }}
          onkeydown={(event) => {
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
              event.preventDefault();
              openSources(event.key === 'ArrowUp');
            }
          }}>
          <Plus size={16} aria-hidden="true" /> Add connector <ChevronDown size={14} aria-hidden="true" />
        </button>
        <div id="connector-source-menu" class="source-menu" bind:this={sourceMenu} popover="auto"
          role="menu" tabindex="-1" aria-label="Add connector" style:top={menuTop + 'px'} style:right={menuRight + 'px'}
          ontoggle={(event) => menuOpen = event.newState === 'open'} onkeydown={sourceKeys}>
          <button type="button" role="menuitem" tabindex="-1" onclick={() => chooseSource('git')}>
            <GitBranch size={18} aria-hidden="true" />
            <span><strong>Git repository</strong><small>Import from an HTTPS URL</small></span>
          </button>
          <button type="button" role="menuitem" tabindex="-1" onclick={() => chooseSource('zip')}>
            <FileArchive size={18} aria-hidden="true" />
            <span><strong>Local ZIP file</strong><small>Choose a file from this device</small></span>
          </button>
        </div>
      </div>
    {/if}
  </header>
  {#if checking}
    <p class="muted" role="status">Loading connectors…</p>
  {:else if desktop && !authorized}
    <p>Connector access is unavailable. Reopen {brand.name} to start a new desktop session.</p>
  {:else if !authorized}
    <form onsubmit={unlock} class="access">
      <label>
        Operator token
        <input type="password" bind:value={credential} autocomplete="off" spellcheck="false" required />
      </label>
      <div>
        <p class="muted">Use the daemon’s <code>server.api_token</code>. Access lasts while this panel is open.</p>
        <button class="studio-btn primary" type="submit" disabled={busy}>{busy ? 'Checking…' : 'Unlock connectors'}</button>
      </div>
    </form>
  {:else}
    <MobileApproval {token} onclosed={() => heading?.focus()} />
    {#if adding}
      {#key adding}
        <AddConnector {token} {inventory} source={adding} oncancel={() => void finishImport()} onadded={(id, result, notice) => void finishImport(id, result, notice)} />
      {/key}
    {:else}
    {#if installNotice}<p role="status" class="install-notice">{installNotice}</p>{/if}
    {#if inventory?.apps.length === 0}
      <div class="empty-state"><Cable size={28} strokeWidth={1.5} aria-hidden="true" /><h2>No connectors installed</h2><p class="muted">Add a connector from a Git repository or ZIP file to give your agents access to external capabilities.</p></div>
    {:else if inventory}
      <div class="connector-workspace">
        <nav class="registry" aria-label="Registered connectors">
          <h2>Installed <span class="muted">{inventory.apps.length}</span></h2>
          {#each inventory.apps as entry (entry.id)}
            {@const Icon = icons[entry.ux?.icon ?? 'connector'] ?? Cable}
            <div class="registry-app">
              {#if entry.connections.length === 1}
                {@const connection = entry.connections[0]}
                <button type="button" class="app-row single-connector" aria-current={selected?.scope === 'connection' && selected.id === connection.id ? 'true' : undefined}
                  onclick={() => { selected = { scope: 'connection', id: connection.id }; detailTab = 'manage'; }}>
                  <Icon size={18} strokeWidth={1.75} aria-hidden="true" />
                  <strong class="connector-name">{entry.label}</strong>
                  <span class="connector-status" class:enabled={connection.enabled && !connection.retired && connectionState(connection,entry.configuration_status) === 'Enabled'}>{connectionState(connection,entry.configuration_status)}</span>
                </button>
              {:else}
                <button type="button" class="app-row" aria-label={`${entry.label} ${entry.id} app settings`} aria-current={selected?.scope === 'app' && selected.id === entry.id ? 'true' : undefined}
                  onclick={() => { selected = { scope: 'app', id: entry.id }; detailTab = 'manage'; }}>
                  <Icon size={18} strokeWidth={1.75} aria-hidden="true" />
                  <strong class="connector-name">{entry.label}</strong>
                  {#if entry.connections.length === 0}<span class="connector-status">Setup required</span>{/if}
                </button>
                {#each entry.connections as connection (connection.id)}
                  <button type="button" class="connection-row" aria-current={selected?.scope === 'connection' && selected.id === connection.id ? 'true' : undefined}
                    onclick={() => { selected = { scope: 'connection', id: connection.id }; detailTab = 'manage'; }}>
                    <span>{connection.id}</span><span class="connector-status" class:enabled={connection.enabled && !connection.retired && connectionState(connection,entry.configuration_status) === 'Enabled'}>{connectionState(connection,entry.configuration_status)}</span>
                  </button>
                {/each}
              {/if}
            </div>
          {/each}
        </nav>
        {#if selected && app}
          <article class="connector-main" aria-label={`${app.label} details`}>
            <header class="detail-header">
              <div><h2>{app.label}</h2><p class="muted">{selected.scope === 'app' ? 'App settings' : account?.id}{app.version ? ` · v${app.version}` : ''}</p></div>
              {#if account}<span class="connector-status" class:enabled={account.enabled && !account.retired && connectionState(account,app.configuration_status) === 'Enabled'}>{connectionState(account,app.configuration_status)}</span>{/if}
            </header>
            {#if app.ux}<p class="muted">{app.ux.summary}</p>{/if}
            <div class="detail-nav" role="tablist" tabindex="-1" aria-label="Connector sections" onkeydown={selectTabFromKeyboard}>
              <button id="connector-manage-tab" role="tab" type="button" tabindex={detailTab === 'manage' ? 0 : -1}
                aria-controls="connector-manage" aria-selected={detailTab === 'manage'} onclick={() => detailTab = 'manage'}>Manage</button>
              {#if app.connections.length === 1 && selected.scope === 'connection'}
                <button id="connector-app-tab" role="tab" type="button" tabindex={detailTab === 'app' ? 0 : -1}
                  aria-controls="connector-app" aria-selected={detailTab === 'app'} onclick={() => detailTab = 'app'}>App settings</button>
              {/if}
              <button id="connector-usage-tab" role="tab" type="button" tabindex={detailTab === 'usage' ? 0 : -1}
                aria-controls="connector-usage" aria-selected={detailTab === 'usage'} onclick={() => detailTab = 'usage'}>Usage guide</button>
            </div>
            <div role="tabpanel" id="connector-manage" aria-labelledby="connector-manage-tab" hidden={detailTab !== 'manage'}>
              {#key selected.scope + ':' + selected.id}
                <ConnectorDetail scope={selected.scope} id={selected.id} label={app.label} {account} {token} onrefresh={() => void load(token)} onunauthorized={lock} />
              {/key}
            </div>
            {#if app.connections.length === 1 && selected.scope === 'connection'}
              <div role="tabpanel" id="connector-app" aria-labelledby="connector-app-tab" hidden={detailTab !== 'app'}>
                {#if detailTab === 'app'}
                  {#key app.id}
                    <ConnectorDetail scope="app" id={app.id} label={app.label} {token} onrefresh={() => void load(token)} onunauthorized={lock} />
                  {/key}
                {/if}
              </div>
            {/if}
            <div role="tabpanel" id="connector-usage" aria-labelledby="connector-usage-tab" hidden={detailTab !== 'usage'}>
              {#if detailTab === 'usage'}<ConnectorUsage {app} />{/if}
            </div>
          </article>
        {/if}
      </div>
    {/if}
    {/if}
  {/if}
  {#if error}<p class="form-error" role="alert">{error}</p>{/if}
</section>
{/if}

<style>
  .registry, .access { display: grid; gap: var(--ds-space-4); }
  .header-actions { display: flex; align-items: center; flex-wrap: wrap; margin-inline-start: auto; gap: var(--ds-space-2); }
  .source-menu {
    position: fixed; inset: auto; margin: 0; width: min(17rem, calc(100vw - var(--ds-space-8)));
    block-size: max-content; max-block-size: calc(100dvh - var(--ds-space-8));
    overflow: auto; padding: var(--ds-space-1);
    border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control);
    background: var(--ds-color-surface-raised); color: var(--ds-color-text); box-shadow: var(--ds-shadow-popover);
  }
  .source-menu:popover-open { display: grid; align-content: start; gap: var(--ds-space-1); }
  .source-menu button {
    display: flex; align-items: center; gap: var(--ds-space-3); text-align: start;
    padding: var(--ds-space-3); min-height: var(--ds-control-standard);
  }
  .source-menu button:hover, .source-menu button:focus-visible { background: var(--ds-color-hover); }
  .source-menu button:focus-visible { outline-offset: calc(-1 * var(--ds-focus-width)); }
  .source-menu span { display: grid; gap: var(--ds-space-1); min-width: 0; }
  .source-menu strong { font-size: var(--ds-font-nav); font-weight: var(--ds-weight-semibold); }
  .source-menu small { font-size: var(--ds-font-caption); color: var(--ds-color-muted); }
  .access { max-inline-size: 28rem; }
  .access p { margin-bottom: var(--ds-space-3); }
  .connector-workspace { display: grid; grid-template-columns: minmax(12rem, 17rem) minmax(0, 1fr); gap: var(--ds-space-6); align-items: start; }
  .registry { display: flex; flex-direction: column; gap: 0; min-inline-size: 0; border-inline-end: 1px solid var(--ds-color-border); padding-inline-end: var(--ds-space-3); }
  .registry h2 { display: flex; justify-content: space-between; align-items: center; font-size: var(--ds-font-nav); font-weight: var(--ds-weight-semibold); padding: var(--ds-space-2) var(--ds-space-3) var(--ds-space-3); }
  .registry-app { display: grid; gap: 2px; padding-block: var(--ds-space-1); border-block-start: 1px solid var(--ds-color-border-subtle); }
  .registry-app button { display: flex; align-items: center; gap: var(--ds-space-2); min-height: 44px; width: 100%; text-align: start; padding: var(--ds-space-2) var(--ds-space-3); border-radius: var(--ds-radius-control); overflow-wrap: anywhere; }
  .registry-app button:hover { background: var(--ds-color-hover); }
  .registry-app [aria-current] { background: var(--ds-color-hover); box-shadow: inset 0 0 0 1px var(--ds-color-border); }
  .connector-name { flex: 1; min-inline-size: 0; font-weight: var(--ds-weight-semibold); font-size: var(--ds-font-nav); }
  .app-row .connector-status { margin-inline-start: auto; }
  .registry-app .connection-row { justify-content: space-between; font-size: var(--ds-font-nav); padding-inline-start: calc(var(--ds-space-3) + 18px + var(--ds-space-2)); }
  .connection-row > span:first-child { min-width: 0; }
  .connector-status { display: inline-flex; flex-shrink: 0; align-items: center; gap: 5px; color: var(--ds-color-muted); font-size: var(--ds-font-caption); white-space: normal; max-inline-size: 55%; }
  .connector-status::before { content: ''; flex-shrink: 0; inline-size: 7px; block-size: 7px; border-radius: 50%; background: currentColor; }
  .connector-status.enabled::before { background: var(--ds-color-success); }
  .connector-main { display: grid; gap: var(--ds-space-4); min-inline-size: 0; }
  .detail-header { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--ds-space-3); }
  .detail-header h2 { font-size: var(--ds-font-page); font-weight: var(--ds-weight-heading); line-height: 1.2; overflow-wrap: anywhere; }
  .detail-header p { margin-block-start: var(--ds-space-1); font-size: var(--ds-font-nav); }
  .detail-nav { border-block-end: 1px solid var(--ds-color-border-subtle); }
  .install-notice { padding-block: var(--ds-space-2); font-size: var(--ds-font-nav); }
  .empty-state { display: grid; gap: var(--ds-space-3); justify-items: start; max-width: 34rem; padding-block: var(--ds-space-6); }
  .empty-state h2 { font-size: var(--ds-font-dialog); font-weight: var(--ds-weight-semibold); }
  @media (max-width: 850px) {
    .connector-workspace { grid-template-columns: minmax(0, 1fr); gap: var(--ds-space-5); }
    .registry { border-inline-end: 0; padding-inline-end: 0; border-block-end: 1px solid var(--ds-color-border); }
    .registry-app button { min-height: 44px; }
  }
</style>
