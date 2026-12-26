<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { SvelteMap } from 'svelte/reactivity';
  import { brand } from '../../shared/brand.generated';
  import { Search, Plus } from '@lucide/svelte';
  import ProviderCard from './ProviderCard.svelte';
 import ChatGPTConnections from './ChatGPTConnections.svelte';
 import { isConnectorOperatorOrigin } from '../../shared/api/connector-origin';
 const hostOperator = isConnectorOperatorOrigin(window.location.origin);
  import Modal from '../../shared/ui/Modal.svelte';
  import {
    listProviders,
    listProviderModels,
    refreshProviderModels,
    deleteProvider,
    type ModelsResult,
    type Provider,
    getModelCatalog,
    refreshModelCatalog,
    type ModelCatalogStatus,
    type CatalogRefreshResult,
    type ModelCatalog,
  } from '../../shared/api/client';
  import ProviderEditor from './ProviderEditor.svelte';
  import ProviderDetails from './ProviderDetails.svelte';
  import { mutationGuidance } from './provider-mutation-guidance';

  // Live, read-only-on-config / managed-on-files provider view.
  type LoadState =
    | { kind: 'loading' }
    | { kind: 'ready'; list: Provider[] }
    | { kind: 'error'; message: string };

  let load = $state<LoadState>({ kind: 'loading' });
  let query = $state('');
 let chatGPTAvailable = $state(false);
 let choosingProvider = $state(false);
 let addingChatGPT = $state(false);
  let detailName = $state('');
  let catalog = $state<ModelCatalog | null>(null);
  const results = new SvelteMap<string, ModelsResult>();
  const running = new SvelteMap<string, boolean>();
  const revisions = new Map<string, number>();
  let generation = 0;
  let catalogGeneration = 0;
  let loadError = $state('');
  let reloading = $state(false);
  let alive = true;
  const filtered = $derived(load.kind === 'ready' ? load.list.filter(p => (!chatGPTAvailable || p.origin !== 'account') && p.name.toLowerCase().includes(query.trim().toLowerCase())) : []);
  const selected = $derived(load.kind === 'ready' ? load.list.find(p => p.name === detailName) : undefined);
  const testResult = $derived(selected ? results.get(selected.name) : undefined);
  const testing = $derived(selected ? !!running.get(selected.name) : false);

  // Add/edit form state (managed providers only).
  let showForm = $state(false);
  let editing = $state<Provider | null>(null);
  let confirmingDelete = $state<Provider | null>(null);
  let deleting = $state(false);
  let deleteError = $state('');

  // The model-metadata snapshot (what a model IS): its status, the one
  // explicit refresh, and the per-model labels. Opening this section never
  // refreshes — only the button does.
  let snapshot = $state<ModelCatalogStatus | null>(null);
  let refreshingCatalog = $state(false);
  let catalogOutcome = $state<CatalogRefreshResult | null>(null);
  const STALE_AFTER_DAYS = 30;

  $effect(() => {
    untrack(() => void reload());
    return () => { alive = false; };
  });

  async function reload() {
    const attempt = ++generation;
    reloading = true;
    loadError = '';
    if (load.kind !== 'ready') load = { kind: 'loading' };
    try {
      const list = await listProviders();
      if (generation !== attempt) return;
      const previous = load.kind === 'ready' ? load.list : [];
      for (const old of previous) {
        const next = list.find(p => p.name === old.name);
        if (!next || JSON.stringify(next) !== JSON.stringify(old)) invalidateProvider(old.name);
      }
      load = { kind: 'ready', list };
      if (detailName && !list.some(p => p.name === detailName)) detailName = '';
      await readCatalog();
    } catch (err) {
      if (generation !== attempt) return;
      const message = err instanceof Error ? err.message : String(err);
      if (load.kind === 'ready') loadError = message;
      else load = { kind: 'error', message };
    } finally {
      if (generation === attempt) reloading = false;
    }
  }

  async function readCatalog() {
    const attempt = ++catalogGeneration;
    try {
      const next = await getModelCatalog();
      if (attempt !== catalogGeneration) return;
      catalog = next;
      snapshot = next.catalog ?? null;
    } catch {
      // Preserve the last successfully read catalog.
    }
  }

  function invalidateProvider(name: string) {
    revisions.set(name, (revisions.get(name) ?? 0) + 1);
    results.delete(name);
  }

  function modelSummary(name: string): string {
    const models = catalog?.models?.filter(m => m.provider === name) ?? [];
    const verified = models.filter(m => m.chat_capability === 'chat').length;
    const unverified = models.filter(m => !m.chat_capability || m.chat_capability === 'unknown').length;
    if (!models.length && !Object.hasOwn(catalog?.refreshed_at ?? {}, name)) return 'Models not checked';
    if (unverified) return `${verified} chat · ${unverified} unverified`;
    return `${verified} chat ${verified === 1 ? 'model' : 'models'}`;
  }

  function modelOutcome(name: string) {
    const result = results.get(name);
    return result?.ok ? `Connection OK · ${result.models.length} ${result.models.length === 1 ? "model" : "models"} returned` : '';
  }

  function modelFailure(name: string) {
    const result = results.get(name);
    return result && !result.ok ? 'Connection failed. View details for recovery.' : '';
  }

  async function discover(name: string, refresh: boolean) {
    if (running.get(name)) return;
    const revision = revisions.get(name) ?? 0;
    running.set(name, true);
    try {
      const result = await (refresh ? refreshProviderModels(name) : listProviderModels(name));
      if (result.ok && !Array.isArray(result.models)) throw new Error('Malformed model list');
      if ((revisions.get(name) ?? 0) === revision) results.set(name, result);
      if (result.ok) {
        window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
        await readCatalog();
      }
    } catch {
      if ((revisions.get(name) ?? 0) === revision) {
        results.set(name, { ok: false, reason: 'malformed', message: 'Could not read the model list.' });
      }
      window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
      await readCatalog();
    } finally {
      running.delete(name);
    }
  }
  function openDetails(name: string) {
    detailName = name;
  }

  function openEditor(provider: Provider | null) {
    editing = provider;
    showForm = true;
  }

  async function providerSaved(name: string) {
    if (editing) invalidateProvider(editing.name);
    window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
    await reload();
    if (!alive) return;
    showForm = false;
    await tick();
    if (!alive) return;
    (document.getElementById(`provider-edit-${name}`) ?? document.getElementById('provider-add'))?.focus();
  }

  async function reconcileUnconfirmed() {
    if (editing) invalidateProvider(editing.name);
    window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
    await reload();
  }

  async function confirmDelete() {
    if (!confirmingDelete || deleting) return;
    deleting = true;
    deleteError = '';
    const name = confirmingDelete.name;
    try {
      const result = await deleteProvider(name);
      if (!result.ok) {
        deleteError = mutationGuidance[result.code];
        return;
      }
      invalidateProvider(name);
      window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
      await reload();
      if (!alive) return;
      confirmingDelete = null;
      detailName = '';
      await tick();
      if (alive) document.getElementById('provider-add')?.focus();
    } catch {
      deleteError = 'Could not confirm removal. Close the dialog and reload the provider list before trying again.';
      await reload();
    } finally {
      deleting = false;
    }
  }
  async function refreshCatalog() {
    if (refreshingCatalog) return;
    refreshingCatalog = true;
    try {
      catalogOutcome = await refreshModelCatalog();
      if (catalogOutcome.ok) {
        if (!catalogOutcome.status || typeof catalogOutcome.status.source !== 'string') throw new Error('Invalid catalog status');
        catalogGeneration++;
        snapshot = catalogOutcome.status;
        window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
        await readCatalog();
      }
    } catch {
      catalogOutcome = { ok: false, code: 'daemon', message: 'Could not confirm the catalog refresh. The last known metadata is retained.' };
      window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
      await readCatalog();
    } finally {
      refreshingCatalog = false;
    }
  }

  // Scheme, host and path — a URL's query is the operator's business.
  function describeSource(url: string): string {
    try {
      const u = new URL(url);
      return `${u.protocol}//${u.host}${u.pathname}`;
    } catch {
      return url;
    }
  }

  // The fetch date and origin, with a stale marker after 30 days —
  // measured from the last check when there was one.
  function snapshotLine(st: ModelCatalogStatus): { text: string; stale: boolean } {
    const reference = st.last_checked_at ?? st.fetched_at;
    const then = Date.parse(reference);
    const days = Number.isFinite(then) ? Math.floor((Date.now() - then) / 86_400_000) : 0;
    const date = Number.isFinite(then) ? new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' }).format(new Date(then)) : 'an unknown date';
    const checked = st.last_checked_at ? 'last checked' : 'fetched';
    return {
      text: `${st.models.toLocaleString()} models from ${st.vendors.toLocaleString()} vendors · ${checked} ${date} · ${st.origin === 'refreshed' ? 'refreshed' : 'bundled with this version'}`,
      stale: days >= STALE_AFTER_DAYS,
    };
  }

</script>

<section aria-label="Providers">
  {#if load.kind === 'loading'}
    <p class="muted" role="status">Loading providers…</p>
  {:else if load.kind === 'error'}
    <div class="daemon-error" role="alert">
      <p><strong>Daemon unreachable.</strong> {load.message}</p>
      <p class="muted">Start the daemon (<code>task dev:all</code>) and retry. No fixture data is shown.</p>
      <button class="secondary" onclick={() => void reload()}>Retry</button>
    </div>
  {:else}
    <div class="provider-toolbar">
      <label class="search"><Search size={16} aria-hidden="true" /><input aria-label="Search providers" placeholder="Search providers…" bind:value={query} /></label>
      <button id="provider-add" class="primary" disabled={!!loadError || reloading} onclick={() => { if (chatGPTAvailable || !hostOperator) choosingProvider = true; else openEditor(null); }}><Plus size={16} aria-hidden="true" /> Add provider</button>
    </div>
    {#if loadError}<p role="alert">{loadError} <button class="secondary" onclick={() => void reload()}>Retry</button></p>{/if}
    {#if !load.list.length && !chatGPTAvailable}
      <p class="empty">No providers configured.</p>
    {:else if !filtered.length && !chatGPTAvailable}
      <p class="empty">No providers match your search.</p>
    {:else}
      <div class="provider-grid">
        {#each filtered as provider (provider.name)}
          <ProviderCard {provider} modelSummary={modelSummary(provider.name)} busy={!!running.get(provider.name)} actionsDisabled={!!loadError || reloading} failure={modelFailure(provider.name)} outcome={modelOutcome(provider.name)} onview={() => openDetails(provider.name)} onedit={() => openEditor(provider)} onrefresh={() => void discover(provider.name, true)} />
        {/each}
      </div>
    {/if}
  {/if}

  <ChatGPTConnections {query} adding={addingChatGPT} oncloseAdd={() => addingChatGPT = false} onavailability={(value) => chatGPTAvailable = value} onchanged={() => void reload()} />

  {#if choosingProvider}
    <Modal label="Add provider" kind="dialog" compact onclose={() => choosingProvider = false}>
      <div class="provider-form">
        <h3>Add provider</h3>
        <button class="secondary" disabled={!hostOperator || !chatGPTAvailable} onclick={() => { choosingProvider = false; addingChatGPT = true; }}>Continue with ChatGPT</button>
 {#if !hostOperator}<p class="muted">Connect from the computer running Botworks to authorize a ChatGPT account.</p>{/if}
        <button class="secondary" onclick={() => { choosingProvider = false; openEditor(null); }}>API provider</button>
      </div>
    </Modal>
  {/if}

  {#if selected}
    {#key selected.name}
      <ProviderDetails provider={selected} cachedModels={catalog?.models?.filter(model => model.provider === selected?.name) ?? []}
        {testResult} {testing} actionsDisabled={!!loadError || reloading} onclose={() => detailName = ''} ontest={() => void discover(selected!.name, false)}
        ondelete={() => { deleteError = ''; confirmingDelete = selected ?? null; }} />
    {/key}
  {/if}

  {#if load.kind === 'ready'}
    <section class="catalog-status" aria-label="Model metadata">
      <details class="metadata-disclosure">
        <summary>
          <strong>Model metadata</strong>
          {#if snapshot && snapshot.source !== 'none'}
            {@const line = snapshotLine(snapshot)}
            <small>{line.text}{#if line.stale}<span class="badge warn">stale</span>{/if}</small>
          {/if}
        </summary>
      {#if snapshot && snapshot.source !== 'none'}
        <p class="muted">What a model is — its context window, max output, tools and reasoning — comes from <code>{describeSource(snapshot.source)}</code>, bound to each provider's endpoint. Your <code>model_limits.yaml</code> always wins.</p>
        {#if snapshot.refresh_enabled}
          <div class="actions">
            <button class="secondary" disabled={refreshingCatalog} onclick={() => void refreshCatalog()}>{refreshingCatalog ? 'Refreshing…' : 'Refresh catalog'}</button>
          </div>
          <small class="muted">One request to the catalog, on your click. {brand.name} never fetches it on its own.</small>
        {:else}
          <small class="muted">Refresh is off: no catalog URL is configured (<code>model_catalog.url</code> in config.yaml).</small>
        {/if}
        {#if catalogOutcome}
          {#if catalogOutcome.ok}
            <p class="outcome ok" role="status">{catalogOutcome.status.note ? catalogOutcome.status.note : catalogOutcome.status.last_checked_at && catalogOutcome.status.last_checked_at !== catalogOutcome.status.fetched_at ? 'Catalog current' : 'Catalog fetched'} — {snapshotLine(catalogOutcome.status).text}.</p>
          {:else}
            <p class="outcome err" role="alert">{catalogOutcome.message}</p>
          {/if}
        {/if}
      {:else}
        <p class="muted" role="status">{snapshot?.source === 'none' ? 'The daemon could not load a model-metadata snapshot — the bundled one failed its check, a broken build. Context windows fall back to 128k; the daemon log says why.' : 'The daemon did not report a model-metadata snapshot.'}</p>
      {/if}
      </details>
    </section>
  {/if}

  {#if showForm}
    <ProviderEditor {editing} onclose={() => showForm = false} onsaved={providerSaved} onuncertain={reconcileUnconfirmed} />
  {/if}

  {#if confirmingDelete}
    <Modal label="Delete provider" kind="dialog" compact onclose={() => { if (!deleting) confirmingDelete = null; }}>
      <div class="provider-form">
        <h3>Delete {confirmingDelete.name}?</h3>
        <p class="muted">The provider file is removed{confirmingDelete.credential === 'keyring' ? ' and its stored API key is deleted from the OS keyring' : ''}. This cannot be undone.</p>
        {#if deleteError}<p class="form-error" role="alert">{deleteError}</p>{/if}
        <div class="form-actions">
          <button class="secondary" disabled={deleting} onclick={() => (confirmingDelete = null)}>Cancel</button>
          <button class="danger" disabled={deleting} onclick={() => void confirmDelete()}>{deleting ? 'Deleting…' : 'Delete'}</button>
        </div>
      </div>
    </Modal>
  {/if}
</section>


<style>
  small { display: block; font-size: 0.75rem; color: var(--ds-color-muted); margin-top: var(--ds-space-1); }
  .provider-toolbar { display:flex; align-items:center; justify-content:space-between; flex-wrap:wrap; gap:8px; margin-bottom:16px; }
  .search { display:flex; flex-direction:row; align-items:center; gap:7px; flex:1 1 240px; max-width:340px; min-width:0; padding:7px 10px; border:1px solid var(--ds-color-border); border-radius:var(--ds-radius-control); background:var(--ds-color-field); }
  .search input { border:0; padding:0; background:transparent; min-width:0; width:100%; }
  .search:focus-within { outline:2px solid var(--ds-color-focus); outline-offset:1px; }
  .provider-grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(min(100%,300px),1fr)); gap:16px; }
  @media(max-width:800px) { .search { max-width:none; flex:1 0 100%; } .provider-toolbar .primary { min-height:44px; } }
  .catalog-status { margin-top: var(--ds-space-6); padding-top: var(--ds-space-4); border-top: 1px solid var(--ds-color-border); display: grid; gap: var(--ds-space-2); }
  .metadata-disclosure summary { cursor:pointer; padding:var(--ds-space-2) 0; min-width:0; }
  .metadata-disclosure summary small { margin-inline-start:18px; }
  .metadata-disclosure[open] > :not(summary) { margin:var(--ds-space-2) 0; }
  .catalog-status .actions { margin: var(--ds-space-2) 0; }
  .catalog-status .badge.warn { margin-left: var(--ds-space-2); }
  .catalog-status .outcome.ok { color: var(--ds-color-text); margin: 0; }
  .catalog-status .outcome.err { color: var(--ds-color-danger-text); margin: 0; }
  .actions { display: flex; align-items: center; gap: var(--ds-space-2); flex-wrap: wrap; margin: var(--ds-space-6) 0; }
  .daemon-error { display: grid; gap: var(--ds-space-3); border: 1px solid var(--ds-color-border); padding: var(--ds-space-4); border-radius: var(--ds-radius-control); }
  .empty { padding:24px; text-align:center; color:var(--ds-color-muted); }
  .provider-form { padding: var(--ds-space-6); display: grid; gap: var(--ds-space-4); max-height: 90vh; overflow-y: auto; }
  .provider-form h3 { font-size: 1rem; font-weight: 600; }
  .form-actions { display: flex; justify-content: flex-end; gap: var(--ds-space-2); }
</style>
