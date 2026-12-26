<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  import { listWardWorkspace, relocateWard, type WardSummary } from '../../shared/api/client';

  let { onclose }: { onclose: () => void } = $props();
  let wards = $state<WardSummary[]>([]);
  let selected = $state<WardSummary | null>(null);
  let path = $state('');
  let field = $state<HTMLInputElement>();
  let loading = $state(true);
  let saving = $state(false);
  let error = $state('');
  let status = $state('');

  async function load() {
    loading = true;
    error = '';
    try { wards = (await listWardWorkspace()).wards; }
    catch { error = 'Could not load ward locations.'; }
    finally { loading = false; }
  }

  async function select(ward: WardSummary) {
    selected = ward;
    path = '';
    error = '';
    status = '';
    await tick();
    field?.focus();
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (!selected || saving || !path.trim()) return;
    const ward = selected;
    saving = true;
    error = '';
    try {
      const mode = ward.location?.orphaned ? 'relink' : 'move';
      const result = await relocateWard(ward.name, { path: path.trim(), mode });
      if (!result.ok) {
        error = result.error;
        return;
      }
      selected = null;
      await load();
      status = mode === 'move' ? `Moved ${ward.name}.` : `Relinked ${ward.name}.`;
    } finally { saving = false; }
  }

  onMount(() => { void load(); });
</script>

<Modal label="Ward locations" kind="dialog" compact onclose={() => { if (!saving) onclose(); }}>
  <section class="locations">
    <h2>Ward locations</h2>
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    {#if status}<p class="muted" role="status">{status}</p>{/if}
    {#if selected}
      <form onsubmit={save}>
        <p class="selected-name">{selected.name}</p>
        <p class="muted path">{selected.location?.path}</p>
        <label>
          {selected.location?.orphaned ? 'Current folder path' : 'New folder path'}
          <input bind:this={field!} bind:value={path} required class="mono" placeholder="Enter an absolute path" />
        </label>
        <p class="muted">{selected.location?.orphaned ? 'Choose the original ward folder at its new location.' : 'Enter the full destination path. The destination folder must not already exist.'}</p>
        <footer>
          <button class="studio-btn" type="button" disabled={saving} onclick={() => { selected = null; error = ''; }}>Back</button>
          <button class="studio-btn primary" disabled={saving || !path.trim()}>{saving ? 'Saving…' : selected.location?.orphaned ? 'Relink folder' : 'Move folder'}</button>
        </footer>
      </form>
    {:else}
      {#if loading}
        <p class="muted" role="status">Loading ward locations…</p>
      {:else if error}
        <button class="studio-btn" type="button" onclick={() => void load()}>Retry</button>
      {:else if !wards.length}
        <p class="muted">Create an agent to set up your first ward.</p>
      {:else}
        <ul>
          {#each wards as ward (ward.name)}
            <li>
              <div><strong>{ward.name}</strong>
                {#if ward.location?.orphaned}<span class="muted">Folder missing</span>{/if}
                <p class="muted path">{ward.location?.path}</p>
              </div>
              {#if ward.location}
                <button class="studio-btn" type="button" aria-label={`${ward.location.orphaned ? 'Relink' : 'Move'} ${ward.name}`} onclick={() => void select(ward)}>{ward.location.orphaned ? 'Relink…' : 'Move…'}</button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      <footer><button class="studio-btn" type="button" onclick={onclose}>Done</button></footer>
    {/if}
  </section>
</Modal>

<style>
  .locations { display: grid; gap: var(--ds-space-4); padding: var(--ds-space-6); max-height: min(75vh, 40rem); overflow: auto; }
  h2, p, ul { margin: 0; }
  h2 { font-size: 1.25rem; }
  ul { list-style: none; padding: 0; }
  li { display: flex; align-items: center; justify-content: space-between; gap: var(--ds-space-4); padding-block: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); }
  li > div { min-width: 0; }
  li span { margin-inline-start: var(--ds-space-2); }
  .path { overflow-wrap: anywhere; }
  .selected-name { font-weight: 600; }
  form, label { display: grid; gap: var(--ds-space-2); }
  input { width: 100%; }
  footer { display: flex; justify-content: flex-end; gap: var(--ds-space-2); }
  .error { color: var(--ds-color-danger-text); }
</style>
