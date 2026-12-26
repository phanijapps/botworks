<script lang="ts">
  import { Server } from '@lucide/svelte';
  import {
    listProviders,
    listProviderModels,
    refreshProviderModels,
    createProvider,
    updateProvider,
    deleteProvider,
    type CredentialInput,
    type ModelsFailureReason,
    type ModelsResult,
    type MutationFailure,
    type Provider,
    getModelCatalog,
    refreshModelCatalog,
    type ModelCatalogStatus,
    type CatalogRefreshResult,
    type Model,
  } from '../../shared/api/client';
  import { fmtTokens } from '../../entities/timeline-event/analysisText';

  // Live, read-only-on-config / managed-on-files provider view.
  type LoadState =
    | { kind: 'loading' }
    | { kind: 'ready'; list: Provider[] }
    | { kind: 'error'; message: string };

  let load = $state<LoadState>({ kind: 'loading' });
  let providerIndex = $state(0);
  let testResult = $state<ModelsResult | null>(null);
  let testing = $state(false);

  // Add/edit form state (managed providers only).
  let showForm = $state(false);
  let editing = $state<Provider | null>(null);
  let formName = $state('');
  let formUrl = $state('');
  let formLocality = $state<'unknown' | 'local' | 'cloud'>('unknown');
  let localityTouched = $state(false);
  let formCredKind = $state<'none' | 'env' | 'keyring'>('none');
  let formCredEnv = $state('');
  let formCredKey = $state('');
  let formError = $state<MutationFailure | null>(null);
  let credError = $state(''); // client-side credential validation
  let saving = $state(false);
  let confirmingDelete = $state<Provider | null>(null);

  // The model-metadata snapshot (what a model IS): its status, the one
  // explicit refresh, and the per-model labels. Opening this section never
  // refreshes — only the button does.
  let snapshot = $state<ModelCatalogStatus | null>(null);
  let refreshingCatalog = $state(false);
  let catalogOutcome = $state<CatalogRefreshResult | null>(null);
  let formCatalog = $state('');
  const STALE_AFTER_DAYS = 30; // display only: a marker, never a fetch

  const managedNamePattern = /^[a-z0-9][a-z0-9-]{0,63}$/;
  // Windows device names can never be file stems (mirrors the backend).
  const reservedNames = new Set(['con', 'prn', 'aux', 'nul', ...Array.from({ length: 9 }, (_, i) => `com${i + 1}`), ...Array.from({ length: 9 }, (_, i) => `lpt${i + 1}`)]);
  const validManagedName = (name: string) => managedNamePattern.test(name) && !reservedNames.has(name);

  $effect(() => {
    void reload();
  });

  async function reload() {
    load = { kind: 'loading' };
    testResult = null;
    try {
      const list = await listProviders();
      load = { kind: 'ready', list };
      // The listing is a read (served from memory); the snapshot's status rides it.
      try {
        snapshot = (await getModelCatalog()).catalog ?? null;
      } catch {
        snapshot = null;
      }
      if (providerIndex >= list.length) providerIndex = 0;
    } catch (err) {
      load = { kind: 'error', message: err instanceof Error ? err.message : String(err) };
    }
  }

  const selected = $derived(load.kind === 'ready' ? load.list[providerIndex] : undefined);

  // Manual catalog refresh: live-fetches this provider's models and
  // updates the daemon's model catalog (the header picker reads it).
  async function refreshModels(name: string) {
    testing = true;
    testResult = null;
    const result = await refreshProviderModels(name);
    const current = selected;
    if (current?.name === name) {
      testResult = result;
    }
    testing = false;
    if (result.ok) window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
  }

  async function testConnection(name: string) {
    testing = true;
    testResult = null;
    const result = await listProviderModels(name);
    const current = selected;
    if (current?.name === name) {
      testResult = result;
    }
    testing = false;
    if (result.ok) window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
  }

  function openCreate() {
    editing = null;
    formName = '';
    formUrl = '';
    formLocality = 'unknown';
    formCatalog = '';
    localityTouched = false;
    formCredKind = 'none';
    formCredEnv = '';
    formCredKey = '';
    formError = null;
    showForm = true;
  }

  function openEdit(p: Provider) {
    editing = p;
    formName = p.name;
    formUrl = p.base_url;
    formLocality = p.locality ?? 'unknown';
    formCatalog = p.catalog ?? '';
    localityTouched = false;
    // Existing credential reference (never its value) preselects the kind.
    formCredKind = p.credential === 'env' || p.credential === 'keyring' ? p.credential : 'none';
    formCredEnv = p.api_key_env ?? '';
    formCredKey = '';
    formError = null;
    showForm = true;
  }

  const testGuidance: Record<ModelsFailureReason, string> = {
    unreachable: 'Could not reach the provider. Check that it is running (for ollama: ollama serve) and that the base URL points at its API root (e.g. http://localhost:11434/v1).',
    unauthorized: 'The provider rejected the credential. Check the credential value — this page never shows secret values.',
    malformed: 'The provider answered, but its model list could not be read. Verify the endpoint is OpenAI-compatible and serves /models.',
    credential_unavailable: 'The stored credential could not be retrieved from the OS keyring (is the keyring service running and unlocked?). The request was not sent without your credential.',
    unknown: 'This provider is no longer in the daemon’s configuration. Reload or check its source file.',
    daemon: 'The daemon connection was lost. Is zbotd running? Retry once it is back.',
  };

  const mutationGuidance: Record<MutationFailure['code'], string> = {
    duplicate_name: 'A provider with that name already exists. Pick another name.',
    origin_protected: 'This provider is declared in ~/.zbot/config.yaml — edit that file instead.',
    provider_limit: 'The provider list is full. Delete one before adding another.',
    keyring_unavailable: 'The OS keyring is unavailable (is it running and unlocked?). The provider was not saved.',
    invalid_provider: 'Check the highlighted fields — names are lowercase kebab (1–64 chars), URLs absolute http(s).',
    invalid_request: 'The request was malformed. Check the fields and retry.',
    daemon: 'The daemon connection failed. Is zbotd running?',
  };

  async function save() {
    formError = null;
    credError = '';
    formName = formName.trim();
    formUrl = formUrl.trim();
    if (!validManagedName(formName) || !/^https?:\/\/.+/.test(formUrl)) {
      // Field-level hints are live under the inputs; name them here too.
      if (!validManagedName(formName)) credErrorUnusedGuard: ;
      formError = {
        code: 'invalid_provider',
        message: !validManagedName(formName)
          ? 'the provider name must be lowercase kebab (1–64 chars, not a reserved device name)'
          : 'the base URL must be absolute http(s), including the API root (e.g. https://api.z.ai/v1)',
      };
      return;
    }
    // Explicit credential intent. Absent credential on edit = retain:
    // keyring with no new key keeps the stored key; env requires a name.
    let credential: CredentialInput | undefined;
    if (formCredKind === 'env') {
      if (!formCredEnv) {
        formError = { code: 'invalid_provider', message: 'env credential needs a variable name' };
        return;
      }
      credential = { kind: 'env', env_name: formCredEnv };
    } else if (formCredKind === 'keyring') {
      if (formCredKey) {
        credential = { kind: 'keyring', key: formCredKey };
      } else if (editing === null || editing.credential !== 'keyring') {
        credError = 'Enter the API key to store in the OS keyring.';
        return;
      } else {
        credential = { kind: 'keyring' }; // edit, blank key: retain the stored key
      }
    } else if (formCredKind === 'none') {
      credential = editing ? { kind: 'none' } : undefined; // clear on edit; nothing to clear on create
    }
    saving = true;
    const result =
      editing === null
        ? await createProvider(formName, formUrl, credential, formLocality === 'unknown' ? undefined : formLocality, formCatalog.trim() || undefined)
        : await updateProvider(editing.name, {
            name: formName !== editing.name ? formName : undefined,
            base_url: formUrl !== editing.base_url ? formUrl : undefined,
            locality: localityTouched ? formLocality : undefined,
            catalog: formCatalog.trim() !== (editing.catalog ?? '') ? formCatalog.trim() : undefined,
            credential,
          });
    saving = false;
    if (result.ok) {
      showForm = false;
      window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
      await reload();
      const name = result.provider?.name ?? formName;
      const list = load.kind === 'ready' ? load.list : [];
      providerIndex = Math.max(0, list.findIndex((p) => p.name === name));
    } else {
      formError = result; // draft stays editable
    }
  }

  async function confirmDelete() {
    if (!confirmingDelete) return;
    const result = await deleteProvider(confirmingDelete.name);
    confirmingDelete = null;
    if (!result.ok) {
      formError = result;
      showForm = true;
    }
    window.dispatchEvent(new CustomEvent('karta:models-refreshed'));
    await reload();
  }
  async function refreshCatalog() {
    refreshingCatalog = true;
    catalogOutcome = await refreshModelCatalog();
    if (catalogOutcome.ok) snapshot = catalogOutcome.status;
    refreshingCatalog = false;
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

  // Each model's window with its source — the catalog-min label says what
  // it is: the smallest the catalog publishes, and how to overrule it.
  function windowLabel(m: Model): string {
    if (!m.effective_window) return '';
    const source =
      m.window_source === 'ollama'
        ? 'reported by Ollama'
        : m.window_source === 'file'
          ? 'your model_limits.yaml'
          : m.window_source === 'catalog'
            ? 'models.dev'
            : m.window_source === 'table'
              ? 'limits table'
              : m.window_source === 'catalog-min'
                ? 'the smallest the catalog publishes — pin it in model_limits.yaml if it is too low'
                : '128k fallback';
    const out = m.output_limit ? ` · max output ${fmtTokens(m.output_limit)}` : '';
    return `${fmtTokens(m.effective_window)} · ${source}${out}`;
  }

  function credentialSummary(p: Provider): string {
    if (p.credential === 'env') return p.api_key_env ?? 'environment variable';
    if (p.credential === 'keyring') return 'OS keyring';
    return 'None';
  }

  function credentialHint(p: Provider): string {
    if (p.credential === 'none') return 'This provider needs no credential. No secret values are stored, read, or shown.';
    if (p.credential_status === 'ready') return 'The credential resolves; requests send it as a bearer token.';
    if (p.credential_status === 'unavailable') return 'The OS keyring cannot be reached — check that it is running and unlocked.';
    return 'The credential is referenced but currently unset; requests are sent without it.';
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
  {:else if load.list.length === 0}
    <div class="empty">
      <p class="muted">No providers configured.</p>
      <button class="secondary" onclick={openCreate}>Add provider</button>
    </div>
  {:else}
    <div class="item-list">
      {#each load.list as provider, i}
        <button class:selected={providerIndex === i} aria-pressed={providerIndex === i} onclick={() => { providerIndex = i; testResult = null; }}>
          <Server size={18} />
          <span><strong>{provider.name}</strong><small>{provider.type}{provider.origin === 'config' ? ' · from config.yaml' : ''}</small></span>
          {#if provider.origin === 'file'}<span class="badge">Managed</span>{:else}<span class="badge muted-badge">config.yaml</span>{/if}
          {#if provider.credential !== 'none'}<span class="badge" class:warn={provider.credential_status !== 'ready'}>{provider.credential_status === 'ready' ? 'Credential set' : provider.credential_status === 'unavailable' ? 'Keyring unavailable' : 'Credential missing'}</span>{/if}
        </button>
      {/each}
    </div>
    {#if selected}
      {@const editable = selected.origin === 'file'}
      <div class="fields">
        <label>Provider name<input readonly value={selected.name} /></label>
        <label>Connection type<input readonly value={selected.type} /></label>
        <label class="full">Base URL<input readonly value={selected.base_url} spellcheck="false" /></label>
        <label class="full">Default model locality<input readonly value={selected.locality ?? 'unknown'} /><small class="muted">Used only when a model does not report its locality.</small></label>
        <label class="full">Catalog vendor<input readonly value={selected.catalog ?? 'by address'} spellcheck="false" /><small class="muted">Where this provider's models get their limits and capabilities. By address: matched from the provider's endpoint. Set a vendor to overrule it.</small></label>
        <label class="full">Credential<input readonly value={credentialSummary(selected)} spellcheck="false" /><small class="muted">{credentialHint(selected)}</small></label>
      </div>
      <div class="actions">
        <button class="primary" disabled={testing} onclick={() => void testConnection(selected.name)}>{testing ? 'Testing…' : 'Test connection'}</button>
        <button class="secondary" disabled={testing} onclick={() => void refreshModels(selected.name)}>{testing ? 'Refreshing…' : 'Refresh models'}</button>
        {#if editable}<button class="secondary" onclick={() => openEdit(selected)}>Edit</button>{/if}
        {#if editable}<button class="danger" onclick={() => (confirmingDelete = selected)}>Delete</button>{/if}
        <button class="secondary" onclick={openCreate}>Add provider</button>
      </div>
      {#if testResult}
        {#if testResult.ok}
          <div class="test-result" role="status">
            <h3>Connection OK — models ({testResult.models.length})</h3>
            {#if testResult.models.length === 0}
              <p class="muted">The provider returned an empty model list (for ollama: pull one with <code>ollama pull …</code>).</p>
            {:else}
              <ul class="model-list">{#each testResult.models as model}<li><code>{model.id}</code>{#if windowLabel(model)}<small>{windowLabel(model)}</small>{:else}<small>window unknown</small>{/if}</li>{/each}</ul>
            {/if}
          </div>
        {:else}
          <div class="test-result" role="alert">
            <h3>Connection failed</h3>
            <p>{testGuidance[testResult.reason]}</p>
          </div>
        {/if}
      {/if}
    {/if}
  {/if}

  {#if load.kind === 'ready'}
    <section class="catalog-status" aria-label="Model metadata">
      <h3>Model metadata</h3>
      {#if snapshot && snapshot.source !== 'none'}
        {@const line = snapshotLine(snapshot)}
        <p><strong>{line.text}</strong>{#if line.stale}<span class="badge warn">stale</span>{/if}</p>
        <p class="muted">What a model is — its context window, max output, tools and reasoning — comes from <code>{describeSource(snapshot.source)}</code>, bound to each provider's endpoint. Your <code>model_limits.yaml</code> always wins.</p>
        {#if snapshot.refresh_enabled}
          <div class="actions">
            <button class="secondary" disabled={refreshingCatalog} onclick={() => void refreshCatalog()}>{refreshingCatalog ? 'Refreshing…' : 'Refresh catalog'}</button>
          </div>
          <small class="muted">One request to the catalog, on your click. Karta never fetches it on its own.</small>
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
    </section>
  {/if}

  {#if showForm}
    <div class="form-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) showForm = false; }}>
      <form class="provider-form" aria-label={editing ? 'Edit provider' : 'Add provider'} onsubmit={(e) => { e.preventDefault(); void save(); }}>
        <h3>{editing ? `Edit ${editing.name}` : 'Add provider'}</h3>
        {#if editing}<p class="muted">Changes apply to new model calls. Calls already admitted may finish with their previous settings.</p>{/if}
        <label>Provider name<input bind:value={formName} placeholder="lowercase-kebab" spellcheck="false" />{#if !validManagedName(formName) && formName !== ''}<small class="muted">Lowercase letters, digits, dashes; 1–64 chars; not a reserved device name (e.g. con). The name becomes the file name — use "zai", not "z.ai".</small>{/if}</label>
        <label>Base URL<input bind:value={formUrl} oninput={(event) => { if (editing && event.currentTarget.value !== editing.base_url) { formLocality = 'unknown'; localityTouched = false; } else if (editing && !localityTouched) { formLocality = editing.locality ?? 'unknown'; } }} placeholder="http://localhost:11434/v1" spellcheck="false" />{#if formUrl !== '' && !/^https?:\/\/.+/.test(formUrl.trim())}<small class="muted">Absolute http(s) URL including the API root — did the https:// prefix get lost?</small>{/if}</label>
        <label>Default model locality<select bind:value={formLocality} onchange={() => { localityTouched = true; }}><option value="unknown">Unknown</option><option value="local">Local to this device</option><option value="cloud">Cloud or remote service</option></select><small class="muted">For models that do not report locality. Cloud may send goal content to other cloud models; choose local only when the model runs on this device.</small></label>
        <label>Catalog vendor<input bind:value={formCatalog} placeholder="zai-coding-plan" spellcheck="false" /><small class="muted">Optional. The models.dev vendor this provider's models qualify against first; usually found from the provider's endpoint. Leave empty to match by address.</small></label>
        <fieldset>
          <legend>Credential</legend>
          <label class="radio"><input type="radio" name="cred" value="none" bind:group={formCredKind} />None (e.g. local ollama)</label>
          <label class="radio"><input type="radio" name="cred" value="env" bind:group={formCredKind} />Environment variable</label>
          {#if formCredKind === 'env'}<label>Variable name<input bind:value={formCredEnv} placeholder="ZAI_API_KEY" spellcheck="false" /></label>{/if}
          <label class="radio"><input type="radio" name="cred" value="keyring" bind:group={formCredKind} />Store an API key in the OS keyring</label>
          {#if formCredKind === 'keyring'}<label>API key<input type="password" bind:value={formCredKey} autocomplete="off" /><small class="muted">{editing && editing.credential === 'keyring' ? 'Leave blank to keep the stored key.' : 'Stored once in your OS keyring; never shown again.'}</small></label>{/if}
          {#if credError}<small class="form-error">{credError}</small>{/if}
        </fieldset>
        {#if formError}<p class="form-error" role="alert">{mutationGuidance[formError.code]}{#if formError.code === 'invalid_provider' && formError.message} — {formError.message}{/if}</p>{/if}
        <div class="form-actions">
          <button type="button" class="secondary" onclick={() => (showForm = false)}>Cancel</button>
          <button type="submit" class="primary" disabled={saving}>{saving ? 'Saving…' : editing ? 'Save changes' : 'Create provider'}</button>
        </div>
      </form>
    </div>
  {/if}

  {#if confirmingDelete}
    <div class="form-backdrop" role="presentation" onclick={(e) => { if (e.target === e.currentTarget) confirmingDelete = null; }}>
      <div class="provider-form" role="alertdialog" aria-label="Delete provider">
        <h3>Delete {confirmingDelete.name}?</h3>
        <p class="muted">The provider file is removed{confirmingDelete.credential === 'keyring' ? ' and its stored API key is deleted from the OS keyring' : ''}. This cannot be undone.</p>
        <div class="form-actions">
          <button class="secondary" onclick={() => (confirmingDelete = null)}>Cancel</button>
          <button class="danger" onclick={() => void confirmDelete()}>Delete</button>
        </div>
      </div>
    </div>
  {/if}
</section>


<style>
  .item-list { display: grid; gap: var(--ds-space-2); margin: var(--ds-space-4) 0 var(--ds-space-6); }
  .item-list button { display: flex; align-items: center; text-align: left; gap: var(--ds-space-3); padding: var(--ds-space-3) var(--ds-space-4); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); color: var(--ds-color-muted); transition: background-color 120ms ease, border-color 120ms ease; }
  .item-list button:hover:not(:disabled) { background: var(--ds-color-hover); }
  .item-list button.selected { background: var(--ds-color-hover); border-color: var(--ds-color-focus); }
  .item-list strong { color: var(--ds-color-text); }
  .item-list span:not(.badge) { flex: 1; min-width: 0; }
  .item-list strong { font-weight: 550; overflow-wrap: anywhere; }
  small { display: block; font-size: 0.75rem; color: var(--ds-color-muted); margin-top: var(--ds-space-1); }
  .muted-badge { opacity: 0.8; }
  .fields { display: grid; grid-template-columns: 1fr 1fr; gap: var(--ds-space-6) var(--ds-space-4); margin: var(--ds-space-6) 0; }
  .fields .full { grid-column: 1 / -1; }
  input[readonly] { opacity: 0.9; }
  .catalog-status { margin-top: var(--ds-space-6); padding-top: var(--ds-space-4); border-top: 1px solid var(--ds-color-border); display: grid; gap: var(--ds-space-2); }
  .catalog-status h3 { margin: 0; }
  .catalog-status .badge.warn { margin-left: var(--ds-space-2); }
  .catalog-status .outcome.ok { color: var(--ds-color-text); margin: 0; }
  .catalog-status .outcome.err { color: var(--ds-color-danger-text); margin: 0; }
  .actions { display: flex; align-items: center; gap: var(--ds-space-2); flex-wrap: wrap; margin: var(--ds-space-6) 0; }
  .daemon-error { display: grid; gap: var(--ds-space-3); border: 1px solid var(--ds-color-border); padding: var(--ds-space-4); border-radius: var(--ds-radius-control); }
  .empty { display: grid; gap: var(--ds-space-4); }
  .test-result { border: 1px solid var(--ds-color-border); padding: var(--ds-space-4); border-radius: var(--ds-radius-control); display: grid; gap: var(--ds-space-2); margin-bottom: var(--ds-space-6); }
  .model-list { display: flex; flex-wrap: wrap; gap: var(--ds-space-2); list-style: none; padding: 0; margin: 0; }
  .model-list li { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-1) var(--ds-space-3); font-size: 0.8125rem; overflow-wrap: anywhere; }
  .form-backdrop { position: fixed; inset: 0; background: var(--ds-color-overlay); display: grid; place-items: center; z-index: 5; padding: var(--ds-space-4); }
  .provider-form { background: var(--ds-color-background); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-dialog); padding: var(--ds-space-6); width: min(28rem, 100%); display: grid; gap: var(--ds-space-4); max-height: 90vh; overflow-y: auto; }
  .provider-form h3 { font-size: 1rem; font-weight: 600; }
  .provider-form label { display: grid; gap: var(--ds-space-1); font-size: 0.8125rem; color: var(--ds-color-muted); }
  fieldset { display: grid; gap: var(--ds-space-2); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-3); }
  legend { font-size: 0.75rem; color: var(--ds-color-muted); padding: 0 var(--ds-space-2); }
  .radio { display: flex; align-items: center; gap: var(--ds-space-2); }
  .radio input { width: 16px; height: 16px; }
  .form-actions { display: flex; justify-content: flex-end; gap: var(--ds-space-2); }
</style>
