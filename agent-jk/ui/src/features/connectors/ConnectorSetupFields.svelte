<script lang="ts">
  import { untrack } from 'svelte';
  import type { ConnectorSetupView } from '../../shared/api/client';

  let { view, busy, onsave, onsecret, fieldError = '' }: {
    view: ConnectorSetupView; fieldError?: string;
    busy: boolean;
    onsave: (values: ConnectorSetupView['values']) => Promise<boolean>;
    onsecret: (key: string, value: string) => Promise<void>;
  } = $props();

  const ordinary = $derived(view.fields.filter((field) => field.kind !== 'secret_reference'));
  const grouped = $derived.by(() => { const groups = (view.setup_presentation?.groups ?? []).map(group => ({...group, key: `group:${group.id}`, fields: ordinary.filter(field => view.setup_presentation?.fields[field.key]?.group_id === group.id)})).filter(group=>group.fields.length);return [...groups, {id:'ungrouped',key:'generated:ungrouped',label:'',description:undefined,fields:ordinary.filter(field=>!view.setup_presentation?.fields[field.key]?.group_id)}]; });
  const secrets = $derived(view.fields.filter((field) => field.kind === 'secret_reference'));
  let draft = $state<ConnectorSetupView['values']>(untrack(() => ({ ...view.values })));
  let secret = $state<Record<string, string>>({});
  const prefix = $props.id();

  function save(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    const values: ConnectorSetupView['values'] = {};
    for (const field of ordinary) {
      const value = draft[field.key];
      if (value !== '' && value !== undefined) values[field.key] = value;
    }
    void onsave(values).then((saved) => { if (saved) draft = { ...values }; });
  }

  function writeSecret(key: string, clear = false) {
    if (busy) return;
    const value = clear ? '' : secret[key];
    if (!clear && !value) return;
    secret[key] = '';
    void onsecret(key, value);
  }
</script>

{#if ordinary.length}
  <form class="fields" onsubmit={save}>
    {#each grouped as group (group.key)}
      {#if group.label}<h4>{group.label}</h4>{#if group.description}<p class="muted">{group.description}</p>{/if}{/if}
    {#each group.fields as field (field.key)}
      {@const inputId = `${prefix}-${field.key}`}
      {@const hint = view.setup_presentation?.fields[field.key]}
      {@const fieldInvalid = fieldError === '/values/' + field.key}
      <label for={inputId}>
        {field.label}
        {#if field.validation?.choices?.length}
          <select id={inputId} value={draft[field.key] === undefined ? '' : String(draft[field.key])} required={field.required} disabled={busy} aria-invalid={fieldInvalid || undefined} aria-describedby={hint?.description ? inputId+'-hint' : undefined} onchange={(event) => { const value=event.currentTarget.value;draft[field.key]=value===''?undefined:field.kind==='integer'?Number(value):value; }}>
            <option value="">Select a value</option>
            {#each field.validation.choices as choice (choice.text_value ?? choice.integer_value)}<option value={String(choice.text_value ?? choice.integer_value)}>{choice.label}</option>{/each}
          </select>
        {:else if field.kind === 'boolean'}
          <select id={inputId} value={draft[field.key] === undefined ? '' : String(draft[field.key])} required={field.required} disabled={busy} aria-invalid={fieldInvalid || undefined} aria-describedby={hint?.description ? inputId+'-hint' : undefined}
            onchange={(event) => { const value = event.currentTarget.value; draft[field.key] = value === '' ? undefined : value === 'true'; }}>
            <option value="">Select a value</option><option value="true">Yes</option><option value="false">No</option>
          </select>
        {:else if field.kind === 'integer'}
          <input id={inputId} type="number" step="1" min={field.validation?.minimum} max={field.validation?.maximum} placeholder={hint?.placeholder} value={typeof draft[field.key] === 'number' ? Number(draft[field.key]) : ''}
            required={field.required} disabled={busy} aria-invalid={fieldInvalid || undefined} aria-describedby={hint?.description ? inputId+'-hint' : undefined} oninput={(event) => {
              const input = event.currentTarget; const number = input.valueAsNumber; const valid = !input.validity.badInput && (input.value === '' || Number.isSafeInteger(number)); input.setCustomValidity(valid ? '' : 'Enter a whole number in the supported range.'); if (valid) draft[field.key] = input.value === '' ? undefined : number;
            }} />
        {:else}
          <input id={inputId} type={field.kind === 'url' ? 'url' : 'text'} placeholder={hint?.placeholder} value={typeof draft[field.key] === 'string' ? String(draft[field.key]) : ''}
            required={field.required} disabled={busy} aria-invalid={fieldInvalid || undefined} aria-describedby={hint?.description ? inputId+'-hint' : undefined} oninput={(event) => { const input=event.currentTarget; draft[field.key]=input.value; const n=[...input.value].length; const v=field.validation;input.setCustomValidity(input.value && ((v?.min_length!==undefined&&n<v.min_length)||(v?.max_length!==undefined&&n>v.max_length)) ? 'Check the required length.' : ''); }} />
        {/if}
      </label>
      {#if hint?.description}<p class="muted" id={inputId+'-hint'}>{hint.description}</p>{/if}
      {#if fieldInvalid}<p class="form-error">Check this setting against the required format.</p>{/if}
    {/each}
    {/each}
    <div><button type="submit" class="studio-btn primary" disabled={busy}>Save settings</button></div>
  </form>
{/if}

{#if secrets.length}
  <div class="fields">
    <h4>Secrets</h4>
    {#each secrets as field (field.key)}
      {@const inputId = `${prefix}-${field.key}`}
      <form class="secret" onsubmit={(event) => { event.preventDefault(); writeSecret(field.key); }}>
        <label for={inputId}>{field.label}
          <input id={inputId} type="password" autocomplete="new-password" bind:value={secret[field.key]} disabled={busy} />
        </label>
        {#if view.setup_presentation?.fields[field.key]?.description}<p class="muted">{view.setup_presentation.fields[field.key].description}</p>{/if}
        <p class="muted">{view.secrets[field.key] === 'configured' ? 'Configured' : 'Missing'}{field.required ? ' · Required' : ''}</p>
        <div class="actions">
          <button type="submit" class="studio-btn" disabled={busy || !secret[field.key]}>Save {field.label}</button>
          {#if view.secrets[field.key] === 'configured'}
            <button type="button" class="studio-btn" disabled={busy} onclick={() => writeSecret(field.key, true)}>Clear {field.label}</button>
          {/if}
        </div>
      </form>
    {/each}
  </div>
{/if}

<style>
  .fields, .secret { display: grid; gap: var(--ds-space-3); }
  .secret { min-inline-size: 0; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--ds-space-2); }
</style>
