<script lang="ts">
  import { tick } from 'svelte';
  import { BookOpen, ChevronLeft, ChevronRight, X } from '@lucide/svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  import {
    commitSkillArchive, getSkillDetail, listSkills, previewSkillArchive,
    type ArchivePreview, type RegistryLoadError, type Skill, type SkillDetail,
  } from '../../shared/api/client';

  let { initialSkill = '' }: { initialSkill?: string } = $props();
  $effect(() => { if (initialSkill) void openSkill(initialSkill); });
  let skills = $state<Skill[]>([]);
  let query = $state('');
  const filtered = $derived(skills.filter(skill => (skill.name+' '+skill.description).toLowerCase().includes(query.trim().toLowerCase())));
  let loadErrors = $state<RegistryLoadError[]>([]);
  let listError = $state('');
  let loading = $state(true);
  let selectedName = $state('');
  let detail = $state<SkillDetail>();
  const selected = $derived(detail ?? skills.find((skill) => skill.name === selectedName));
  let detailError = $state('');
  let detailRequest = 0;
  let skillHeading = $state<HTMLHeadingElement>();
  let library = $state<HTMLUListElement>();
  let fileInput: HTMLInputElement;
  let importButton: HTMLButtonElement;
  let preview = $state<ArchivePreview>();
  let previewing = $state(false);
  let importing = $state(false);
  let previewError = $state('');
  let importError = $state('');
  let notice = $state('');

  $effect(() => { void reload(); });
  $effect(() => {
    const refresh = () => void reload();
    window.addEventListener('karta:skills-refreshed', refresh);
    return () => window.removeEventListener('karta:skills-refreshed', refresh);
  });

  async function reload() {
    loading = true;
    listError = '';
    try {
      const result = await listSkills();
      skills = result.skills;
      loadErrors = result.loadErrors;
    } catch (error) {
      listError = error instanceof Error ? error.message : String(error);
    } finally {
      loading = false;
    }
  }

  async function openSkill(name: string) {
    const request = ++detailRequest;
    selectedName = name;
    detail = undefined;
    detailError = '';
    await tick();
    skillHeading?.focus();
    try {
      const result = await getSkillDetail(name);
      if (request === detailRequest) detail = result;
    } catch (error) {
      if (request === detailRequest) detailError = error instanceof Error ? error.message : String(error);
    }
  }

  async function closeSkill() {
    const index = skills.findIndex((skill) => skill.name === selectedName);
    detailRequest++;
    selectedName = '';
    await tick();
    (library?.querySelectorAll('button')[index] ?? importButton)?.focus();
  }

  async function chooseArchive(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file || previewing || importing) return;
    previewing = true;
    notice = '';
    previewError = '';
    importError = '';
    try {
      const result = await previewSkillArchive(file);
      if (result.ok) preview = result.value;
      else previewError = result.message;
    } catch {
      previewError = 'Could not preview the selected archive. Try opening it again.';
    } finally {
      previewing = false;
    }
  }

  async function closePreview() {
    if (importing) return;
    preview = undefined;
    previewError = '';
    importError = '';
    await tick();
    importButton?.focus();
  }

  async function importSkill() {
    if (!preview || importing || importError) return;
    importing = true;
    importError = '';
    try {
      const result = await commitSkillArchive(preview.stagingId);
      if (!result.ok) {
        importError = result.message;
        return;
      }
      if (result.value.status !== 'created') {
        importError = result.value.message || result.value.reason || 'The skill could not be imported.';
        return;
      }
      const { name } = result.value;
      preview = undefined;
      notice = `Imported ${name}.`;
      await Promise.all([reload(), openSkill(name)]);
    } catch {
      importError = 'Could not complete the import. Check the library before importing again.';
    } finally {
      importing = false;
    }
  }
</script>

<section class="workspace-page" aria-label="Skills">
  <header class="workspace-page-head">
    <h1>Skills</h1>
    <button type="button" class="studio-btn primary" bind:this={importButton} disabled={previewing || importing} onclick={() => fileInput.click()}>
      {previewing ? 'Previewing…' : 'Import skill'}
    </button>
    <input type="file" accept=".skill,.zip" bind:this={fileInput} onchange={chooseArchive} class="sr-only" tabindex="-1" aria-label="Import a .skill or .zip archive" />
  </header>

  {#if notice}<p class="muted" role="status">{notice}</p>{/if}
  {#if listError && !selectedName}
    <div class="studio-card skill-card" role="alert">
      <p>Could not load skills. {listError}</p>
      <button type="button" class="studio-btn" onclick={() => void reload()}>Retry</button>
    </div>
  {/if}
  {#if loadErrors.length && !selectedName}
    <details class="studio-card skill-card">
      <summary>{loadErrors.length} skill file{loadErrors.length === 1 ? '' : 's'} failed to load</summary>
      <ul>
        {#each loadErrors as error}<li><code>{error.path}</code> · {error.message}</li>{/each}
      </ul>
    </details>
  {/if}

  {#if selectedName}
    <section class="studio-card skill-card" aria-labelledby="skill-title">
      <button type="button" class="directory-back" onclick={closeSkill}><ChevronLeft size={16} aria-hidden="true" /> All skills</button>
      <h2 id="skill-title" tabindex="-1" bind:this={skillHeading}>{selectedName}</h2>
      {#if selected}
        <p>{selected.description}</p>
        <code class="muted directory-meta">{selected.directory}</code>
        {#if selected.shared}<p class="muted directory-meta">Shared · Read-only in Botworks</p>{/if}
      {/if}
      {#if detailError}
        <p role="alert">{detailError}</p>
        <button type="button" class="studio-btn" onclick={() => void openSkill(selectedName)}>Retry</button>
      {:else if detail}
        <h3 class="directory-meta">SKILL.md</h3>
        <pre class="skill-source">{detail.body}</pre>
      {:else}
        <p class="muted" role="status">Loading skill…</p>
      {/if}
    </section>
  {:else if loading}
    <p class="muted" role="status">Loading skills…</p>
  {:else if skills.length}
    <input type="search" class="skill-search" aria-label="Search skills" placeholder="Search skills" bind:value={query}/>
    {#if !filtered.length}<p class="muted" role="status">No matching skills.</p>{/if}
    <ul class="directory-list" aria-label="Installed skills" bind:this={library}>
      {#each filtered as skill (skill.name)}
        <li class="directory-line">
          <button type="button" class="directory-row" onclick={() => void openSkill(skill.name)}>
            <span class="skill-mark"><BookOpen size={16} aria-hidden="true" /></span>
            <span class="directory-label">
              <strong>{skill.name} <small class="muted source-label">{skill.shared?'Shared':'Botworks'}</small></strong>
              <span class="directory-description muted">{skill.description}</span>
            </span>
            <ChevronRight size={16} class="muted" aria-hidden="true" />
          </button>
        </li>
      {/each}
    </ul>
  {:else if !listError}
    <div class="studio-card skill-card empty">
      <h2>No skills installed</h2>
      <p class="muted">Import a .skill or .zip archive to add one.</p>
    </div>
  {/if}
</section>

{#if preview || previewError}
  <Modal label="Preview imported skill" kind="dialog" compact onclose={closePreview}>
    <div class="workspace-dialog">
      <header class="workspace-dialog-head">
        <h2>Preview imported skill</h2>
        <button type="button" class="icon-button" aria-label="Close preview" disabled={importing} onclick={closePreview}><X size={18} aria-hidden="true" /></button>
      </header>
      <div class="workspace-dialog-content">
        {#if preview}
          <h3>{preview.skill.name}</h3>
          <p>{preview.skill.description}</p>
          <p class="muted">Review this untrusted content before importing.</p>
          <pre class="skill-source">{preview.skill.body}</pre>
          <details>
            <summary>Included files ({preview.skill.files.length})</summary>
            <ul>
              {#each preview.skill.files as file}
                <li><code>{file.path}</code> · {file.size} B{file.executable ? ' · executable' : ''}</li>
              {/each}
            </ul>
          </details>
        {/if}
        {#if previewError}<p role="alert">{previewError}</p>{/if}
      </div>
      <footer class="workspace-dialog-footer">
        {#if importError}<p class="import-error" role="alert">{importError}</p>{/if}
        <button type="button" class="studio-btn" disabled={importing} onclick={closePreview}>{preview ? 'Cancel' : 'Close'}</button>
        {#if preview}
          <button type="button" class="studio-btn primary" disabled={importing || !!importError} onclick={() => void importSkill()}>{importing ? 'Importing…' : 'Import skill'}</button>
        {/if}
      </footer>
    </div>
  </Modal>
{/if}

<style>
  .skill-card { min-width: 0; padding: var(--ds-space-4); display: grid; gap: var(--ds-space-3); overflow-wrap: anywhere; }
  details.skill-card { display: block; }
  .skill-card .studio-btn { justify-self: start; }
  .skill-card :is(h2, h3) { font-weight: var(--ds-weight-semibold); }
  .empty { text-align: center; padding-block: var(--ds-space-8); }
  .skill-mark {
    display: grid; place-items: center; flex: none;
    width: var(--ds-control-standard); height: var(--ds-control-standard);
    border-radius: var(--ds-radius-control); background: var(--ds-color-hover);
  }
  .skill-source {
    min-width: 0; margin: 0; padding: var(--ds-space-3);
    border-radius: var(--ds-radius-control); background: var(--ds-color-field);
    font-family: var(--ds-font-mono); font-size: var(--ds-font-nav);
    white-space: pre-wrap; overflow-wrap: anywhere;
  }
  .workspace-dialog-content { overflow-wrap: anywhere; }
  .import-error { width: 100%; color: var(--ds-color-danger-text); overflow-wrap: anywhere; }
  summary { cursor: pointer; }
.skill-search{max-width:420px;}
.source-label{font-size:var(--ds-font-caption);font-weight:400;margin-inline-start:var(--ds-space-2);}
</style>
