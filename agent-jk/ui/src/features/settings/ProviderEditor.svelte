<script lang="ts">
  import { untrack } from 'svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  import { createProvider, updateProvider, type CredentialInput, type MutationFailure, type Provider } from '../../shared/api/client';
  import { mutationGuidance } from './provider-mutation-guidance';
  import './provider-dialog.css';

  let { editing, onclose, onsaved, onuncertain }: { editing: Provider | null; onclose: () => void; onsaved: (name: string) => Promise<void>; onuncertain: () => Promise<void> } = $props();
  // The parent mounts a fresh editor for each add/edit operation.
  const initial = untrack(() => ({
    name: editing?.name ?? '',
    url: editing?.base_url ?? '',
    locality: editing?.locality ?? 'unknown' as const,
    catalog: editing?.catalog ?? '',
    credential: editing?.credential === 'env' || editing?.credential === 'keyring' ? editing.credential : 'none' as const,
    env: editing?.api_key_env ?? '',
  }));
  let formName = $state(initial.name);
  let formUrl = $state(initial.url);
  let formLocality = $state(initial.locality);
  let localityTouched = $state(false);
  let formCredKind = $state(initial.credential);
  let formCredEnv = $state(initial.env);
  let formCredKey = $state('');
  let formCatalog = $state(initial.catalog);
  let formError = $state<MutationFailure | null>(null);
  let credError = $state('');
  let saving = $state(false);
  let unconfirmed = $state(false);
  let confirmingDiscard = $state(false);
  const dirty = $derived(formName !== initial.name || formUrl !== initial.url ||
    formLocality !== initial.locality || formCatalog !== initial.catalog ||
    formCredKind !== initial.credential || (formCredKind === 'env' && formCredEnv !== initial.env) ||
    (formCredKind === 'keyring' && !!formCredKey));
  function closeEditor() {
    formCredKey = '';
    onclose();
  }
  function requestClose() {
    if (saving) return;
    if (dirty) confirmingDiscard = true;
    else closeEditor();
  }

  const managedNamePattern = /^[a-z0-9][a-z0-9-]{0,63}$/;
  // Windows device names can never be file stems (mirrors the backend).
  const reservedNames = new Set(['con', 'prn', 'aux', 'nul', ...Array.from({ length: 9 }, (_, i) => `com${i + 1}`), ...Array.from({ length: 9 }, (_, i) => `lpt${i + 1}`)]);
  const validManagedName = (name: string) => managedNamePattern.test(name) && !reservedNames.has(name);

  async function save() {
    if (saving || unconfirmed) return;
    formError = null;
    credError = '';
    formName = formName.trim();
    formUrl = formUrl.trim();
    if (!validManagedName(formName) || !/^https?:\/\/.+/.test(formUrl)) {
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
    try {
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
      if (result.ok) {
        const name = result.provider?.name ?? formName;
        formCredKey = '';
        await onsaved(name);
      } else {
        formError = result;
      }
    } catch {
      unconfirmed = true;
      credError = 'Could not confirm the save. The provider list has been reloaded where possible. Close this editor and check the connection before editing again.';
      await onuncertain();
    } finally {
      saving = false;
    }
  }

</script>

    <Modal label={editing ? 'Edit provider' : 'Add provider'} kind="dialog" compact fullOnNarrow onclose={requestClose}>
      <form class="provider-edit provider-dialog" aria-label={editing ? 'Edit provider' : 'Add provider'} onsubmit={(e) => { e.preventDefault(); void save(); }}>
        <header class="provider-head"><h3>{editing ? `Edit ${editing.name}` : 'Add provider'}</h3></header>
        <div class="provider-fields">
          <fieldset class="editor-fields" disabled={saving || unconfirmed}>
          {#if editing}<p class="muted">Changes apply to new model calls. Calls already admitted may finish with their previous settings.</p>{/if}
          <label>Provider name<input bind:value={formName} placeholder="lowercase-kebab" spellcheck="false" />{#if !validManagedName(formName) && formName !== ''}<small class="muted">Lowercase letters, digits, dashes; 1–64 chars; not a reserved device name (e.g. con). The name becomes the file name — use "zai", not "z.ai".</small>{/if}</label>
          <label>Base URL<input bind:value={formUrl} oninput={(event) => { if (editing && event.currentTarget.value !== editing.base_url) { formLocality = 'unknown'; localityTouched = false; } else if (editing && !localityTouched) { formLocality = editing.locality ?? 'unknown'; } }} placeholder="http://localhost:11434/v1" spellcheck="false" />{#if formUrl !== '' && !/^https?:\/\/.+/.test(formUrl.trim())}<small class="muted">Absolute http(s) URL including the API root — did the https:// prefix get lost?</small>{/if}</label>
          <fieldset>
            <legend>Credential</legend>
            <label class="radio"><input type="radio" name="cred" value="none" bind:group={formCredKind} />None (e.g. local ollama)</label>
            <label class="radio"><input type="radio" name="cred" value="env" bind:group={formCredKind} />Environment variable</label>
            {#if formCredKind === 'env'}<label>Variable name<input bind:value={formCredEnv} placeholder="ZAI_API_KEY" spellcheck="false" /></label>{/if}
            <label class="radio"><input type="radio" name="cred" value="keyring" bind:group={formCredKind} />Store an API key in the OS keyring</label>
            {#if formCredKind === 'keyring'}<label>API key<input type="password" bind:value={formCredKey} autocomplete="off" /><small class="muted">{editing && editing.credential === 'keyring' ? 'Leave blank to keep the stored key.' : 'Stored once in your OS keyring; never shown again.'}</small></label>{/if}
          </fieldset>
          <details class="provider-advanced"><summary>Advanced settings</summary>
          <label>Default model locality<select bind:value={formLocality} onchange={() => { localityTouched = true; }}><option value="unknown">Unknown</option><option value="local">Local to this device</option><option value="cloud">Cloud or remote service</option></select><small class="muted">For models that do not report locality. Cloud may send goal content to other cloud models; choose local only when the model runs on this device.</small></label>
          <label>Catalog vendor<input bind:value={formCatalog} placeholder="zai-coding-plan" spellcheck="false" /><small class="muted">Optional. The models.dev vendor this provider's models qualify against first; usually found from the provider's endpoint. Leave empty to match by address.</small></label>
          </details>
          </fieldset>
        </div>
        <footer class="provider-actions form-actions">
          {#if credError}
            <p class="form-error" role="alert">{credError}</p>
          {:else if formError}
            <p class="form-error" role="alert">{mutationGuidance[formError.code]}{#if formError.code === 'invalid_provider' && formError.message} — {formError.message}{/if}</p>
          {/if}
          <button type="button" class="secondary" disabled={saving} onclick={requestClose}>Cancel</button>
          <button type="submit" class="primary" disabled={saving || unconfirmed}>{saving ? 'Saving…' : editing ? 'Save changes' : 'Create provider'}</button>
        </footer>
      </form>
    </Modal>
{#if confirmingDiscard}
  <Modal label="Discard changes" kind="dialog" compact onclose={() => confirmingDiscard = false}>
    <div class="provider-confirm">
      <h3>Discard provider changes?</h3>
      <p class="muted">Your unsaved edits will be lost.</p>
      <div class="form-actions">
        <button class="secondary" onclick={() => confirmingDiscard = false}>Keep editing</button>
        <button class="danger" onclick={closeEditor}>Discard changes</button>
      </div>
    </div>
  </Modal>
{/if}

<style>
  .provider-fields select { min-inline-size: 0; }
  .provider-actions .form-error { flex-basis: 100%; overflow-wrap: anywhere; }
  fieldset { min-inline-size: 0; display: grid; gap: var(--ds-space-2); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-3); }
  fieldset.editor-fields { border:0; padding:0; align-content:start; gap:var(--ds-space-3); }
  legend { font-size: 0.75rem; color: var(--ds-color-muted); padding: 0 var(--ds-space-2); }
  .provider-fields .radio { display: flex; align-items: center; gap: var(--ds-space-2); padding: var(--ds-space-2); border-radius: var(--ds-radius-control); }
  .radio:has(input:checked) { background: var(--ds-color-accent-soft); font-weight: var(--ds-weight-semibold); }
  .radio input { flex: none; inline-size: 16px; block-size: 16px; min-block-size: 0; padding: 0; }
  .provider-advanced { min-width:0; }
  .provider-advanced summary { cursor:pointer; font-size:var(--ds-font-nav); font-weight:var(--ds-weight-semibold); padding:var(--ds-space-2) 0; }
  .provider-advanced label { margin-top:var(--ds-space-3); }
</style>
