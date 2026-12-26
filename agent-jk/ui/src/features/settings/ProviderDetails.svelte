<script lang="ts">
  import Modal from '../../shared/ui/Modal.svelte';
  import { fmtTokens } from '../../shared/ui/format';
  import type { Provider, Model, ModelsFailureReason, ModelsResult } from '../../shared/api/client';
  import './provider-dialog.css';

  let { provider, cachedModels = [], testResult, testing, actionsDisabled = false, onclose, ontest, ondelete }: {
    provider: Provider; cachedModels?: Model[]; testResult?: ModelsResult; testing: boolean; actionsDisabled?: boolean;
    onclose: () => void; ontest: () => void; ondelete: () => void;
  } = $props();
  let modelQuery = $state('');
  const models = $derived(testResult?.ok
    ? testResult.models.map(model => cachedModels.find(cached => cached.id === model.id) ?? model)
    : cachedModels);
  const filteredModels = $derived(models.filter(model => model.id.toLowerCase().includes(modelQuery.trim().toLowerCase())));

  const testGuidance: Record<ModelsFailureReason, string> = {
    unreachable: 'Could not reach the provider. Check that it is running (for ollama: ollama serve) and that the base URL points at its API root (e.g. http://localhost:11434/v1).',
    unauthorized: 'The provider rejected the credential. Check the credential value — this page never shows secret values.',
    malformed: 'The provider answered, but its model list could not be read. Verify the endpoint is OpenAI-compatible and serves /models.',
    credential_unavailable: 'The stored credential could not be retrieved from the OS keyring (is the keyring service running and unlocked?). The request was not sent without your credential.',
    incomplete: 'The request ended before it could finish.',
    unknown: 'This provider is no longer in the daemon’s configuration. Reload or check its source file.',
    daemon: 'The daemon connection was lost. Is zbotd running? Retry once it is back.',
  };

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

<Modal label={`View ${provider.name}`} kind="dialog" compact fullOnNarrow onclose={onclose}>
  <div class="provider-edit provider-dialog">
    <header class="provider-head">
      <h3>{provider.name}</h3>
      <button class="secondary" onclick={onclose}>Close</button>
    </header>
    <div class="provider-fields">
      <div class="fields">
        <label>Provider name<input readonly value={provider.name} /></label>
        <label>Connection type<input readonly value={provider.type} /></label>
        <label class="full">Base URL<input readonly value={provider.base_url} spellcheck="false" /></label>
        <label class="full">Default model locality<input readonly value={provider.locality ?? 'unknown'} /><small class="muted">Used only when a model does not report its locality.</small></label>
        <label class="full">Catalog vendor<input readonly value={provider.catalog ?? 'by address'} spellcheck="false" /><small class="muted">Where this provider's models get their limits and capabilities. By address: matched from the provider's endpoint. Set a vendor to overrule it.</small></label>
        <label class="full">Credential<input readonly value={credentialSummary(provider)} spellcheck="false" /><small class="muted">{credentialHint(provider)}</small></label>
      </div>
      {#if testResult && !testResult.ok}
        <div class="test-result" role="alert">
          <h3>Connection failed</h3>
          <p>{testGuidance[testResult.reason]}</p>
        </div>
      {/if}
      {#if testResult?.ok || cachedModels.length}
        <div class="test-result">
          <h3>{testResult?.ok ? `Connection OK — models (${models.length})` : `Cached models (${models.length})`}</h3>
          {#if !models.length}
            <p class="muted">The provider returned an empty model list (for ollama: pull one with <code>ollama pull …</code>).</p>
          {:else}
            <label>Search models<input placeholder="Search models…" bind:value={modelQuery} /></label>
            <ul class="model-list">
              {#each filteredModels as model}
                <li><code>{model.id}</code><small>{windowLabel(model) || 'window unknown'}</small></li>
              {/each}
            </ul>
            {#if !filteredModels.length}<p class="muted">No models match your search.</p>{/if}
          {/if}
        </div>
      {/if}
    </div>
    <footer class="provider-actions form-actions">
      {#if testResult?.ok}<p class="test-summary" role="status">Connection OK · {models.length} {models.length === 1 ? 'model' : 'models'}</p>{/if}
      {#if testResult && !testResult.ok}<p class="test-summary error" role="status">Connection failed</p>{/if}
      {#if provider.origin === 'file'}<button class="danger" disabled={testing || actionsDisabled} onclick={ondelete}>Delete</button>{/if}
      <button class="primary" disabled={testing || actionsDisabled} onclick={ontest}>{testing ? 'Testing…' : 'Test connection'}</button>
    </footer>
  </div>
</Modal>
<style>
  .fields { display:grid; grid-template-columns:1fr 1fr; gap:var(--ds-space-3); margin:0; }
  .fields .full { grid-column: 1 / -1; }
  input[readonly] { opacity: 0.9; }
  .test-result { border: 1px solid var(--ds-color-border); padding: var(--ds-space-4); border-radius: var(--ds-radius-control); display: grid; gap: var(--ds-space-2); margin-bottom: 0; }
  .model-list { display: grid; grid-template-columns:1fr; gap: var(--ds-space-2); list-style: none; padding: 0; margin: 0; }
  .model-list li { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-1) var(--ds-space-3); font-size: 0.8125rem; overflow-wrap: anywhere; }
  .test-summary { margin:0 auto 0 0; font-size:var(--ds-font-caption); color:var(--ds-color-muted); }
  .test-summary.error { color:var(--ds-color-danger-text); }
  small { display:block; font-size:var(--ds-font-caption); color:var(--ds-color-muted); }
</style>
