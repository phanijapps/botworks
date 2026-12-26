<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { ChevronLeft, ChevronRight, Plus } from '@lucide/svelte';
  import AgentMark from '../../shared/ui/AgentMark.svelte';
  import { deleteAgent, getAgent, type AgentDetail, type AgentEntry } from '../../shared/api/client';
  import type { AgentRoster } from '../../entities/agent/agents.svelte';
  import type { Sessions } from '../../entities/session/session.svelte';
  import AgentOverview from './AgentOverview.svelte';
  import AgentForm from './AgentForm.svelte';
  import type { AgentConfigurationTarget } from './agent-form-rules';
  import WardLocations from './WardLocations.svelte';
  let showLocations = $state(false);

  let {
    roster, sessions, initialAgent = { name: '' }, onopenSession, onconnectors,
    onstartchat, onprofile, onstage, oncancelCreation, oncreated, onskills, onmemory,
  }: {
    roster: AgentRoster; sessions: Sessions; initialAgent?: { name: string; purpose?: string }; oncancelCreation?: () => void; oncreated?: (name: string) => void; onopenSession: (id: string) => void; onconnectors: (id?: string) => void; onskills: () => void; onmemory: () => void;
    onstartchat: (agent: AgentEntry) => void; onstage: (stage: 'directory' | 'create' | 'configure') => void; onprofile: (profile: { name: string; label: string; configure: () => void; back: () => void } | null) => void;
  } = $props();

  let mode = $state<'list' | 'edit'>('list');
  let creating = $state(false);
  let selectedName = $state('');
  let editRequest = 0;
  $effect(() => { editRequest++; selectedName = initialAgent.name; creating = !!initialAgent.purpose; mode = 'list'; editing = null; });
  $effect(() => { const stage = creating ? 'create' : mode === 'edit' ? 'configure' : 'directory'; untrack(() => onstage(stage)); });
  const selected = $derived(roster.wardAgents.find((agent) => agent.name === selectedName));
  $effect(() => {
    const agent = selected;
    const visible = !!agent && mode === 'list' && !creating;
    untrack(() => onprofile(visible && agent ? {
      name: agent.name, label: agent.display_name || agent.name,
      configure: () => void openEdit(agent.name), back: closeDetails,
    } : null));
    return () => onprofile(null);
  });
  let rosterList = $state<HTMLUListElement>();
  let detailHeading = $state<HTMLHeadingElement>();
  let editing = $state<AgentDetail | null>(null);
  let editTarget = $state<AgentConfigurationTarget>();
  let loadErr = $state('');
  let deleting = $state<AgentEntry | null>(null);
  let deleteDialog = $state<HTMLDialogElement>();
  // The Delete button that opened the card: focus returns to it on close
  // (the alertdialog pattern — same as the removal card in App).
  let deleteTrigger = $state<HTMLButtonElement | null>(null);
  // Where focus goes after a confirmed delete: the header's New agent button
  // (the deleted row's own buttons unmount with it).
  let newAgentButton = $state<HTMLButtonElement | null>(null);
  let deleteErr = $state('');
  let deletingBusy = $state(false);

  $effect(() => {
    void roster.refresh();
  });
  $effect(() => {
    if (deleting) deleteDialog?.showModal();
  });

  function openCreate() {
    editRequest++;
    loadErr = '';
    editing = null;
    newAgentButton?.focus();
    creating = true;
  }

  async function openEdit(name: string, target?: AgentConfigurationTarget) {
    const request = ++editRequest;
    await roster.refresh();
    if (request !== editRequest) return;
    if (!roster.wardAgents.some((agent) => agent.name === name)) return;
    loadErr = '';
    const res = await getAgent(name);
    if (request !== editRequest) return;
    if (!res.ok) {
      loadErr = `${res.code}: ${res.error}`;
      return;
    }
    editing = res.data;
    editTarget = target;
    mode = 'edit';
  }

  async function onSaved(saved: AgentDetail) {
    const wasCreating = creating;
    creating = false;
    if (wasCreating) { selectedName = saved.name; oncreated?.(saved.name); }
    mode = 'list';
    editing = null;
    await roster.refresh();
    if (wasCreating) { await tick(); detailHeading?.focus(); }
  }

  async function focusRow(name: string) {
    await tick();
    const row = Array.from(rosterList?.querySelectorAll<HTMLButtonElement>('button[data-agent]') ?? [])
      .find((button) => button.dataset.agent === name);
    (row ?? newAgentButton)?.focus();
  }

  async function openDetails(agent: AgentEntry) {
    editRequest++;
    selectedName = agent.name;
    await tick();
    detailHeading?.focus();
  }

  function closeDetails() {
    editRequest++;
    const name = selectedName;
    selectedName = '';
    void focusRow(name);
  }

  function askDelete(agent: AgentEntry, trigger: HTMLButtonElement) {
    deleteErr = '';
    deleteTrigger = trigger;
    deleting = agent;
  }

  function closeDelete() {
    if (deletingBusy) return;
    deleteDialog?.close();
    deleting = null;
    void tick().then(() => deleteTrigger?.focus());
  }

  async function confirmDelete() {
    if (!deleting || deletingBusy) return;
    deletingBusy = true;
    const name = deleting.name;
    const res = await deleteAgent(name);
    deletingBusy = false;
    if (!res.ok) {
      deleteErr = `${res.code}: ${res.error}`;
      return;
    }
    deleteDialog?.close();
    deleting = null;
    selectedName = '';
    await roster.refresh();
    await tick();
    newAgentButton?.focus();
  }


</script>

<section class="workspace-page" class:authoring-page={creating || mode === 'edit'} class:directory-page={!selected && mode === 'list' && !creating} class:profile-page={!!selected && mode === 'list' && !creating} aria-label="Agents">
  {#if creating}
    <AgentForm initialPurpose={initialAgent.purpose} onsaved={(agent) => void onSaved(agent)} oncancel={() => { creating = false; if (initialAgent.purpose) oncancelCreation?.(); else void tick().then(() => newAgentButton?.focus()); }} />
  {:else if mode === 'edit'}
    <AgentForm initial={editing} initialSection={editTarget} onsaved={(agent) => void onSaved(agent)} oncancel={() => { mode = 'list'; editing = null; }} />
  {:else}
    {#if !selected}<header class="workspace-page-head">
      <div><h1>Agents</h1><p class="muted">Choose an agent to view its work, capabilities and settings.</p></div>
      <div class="header-actions">
        <button type="button" class="studio-btn" onclick={() => { showLocations = true; }}>Ward locations</button>
        <button type="button" class="studio-btn primary" bind:this={newAgentButton} onclick={openCreate}>Create agent</button>
      </div>
    </header>{/if}

    {#if loadErr}
      <p class="banner err" role="alert">{loadErr}</p>
    {/if}

    {#if roster.unavailable}
      <div class="banner err"><p role="alert">Could not load agents.</p><button class="studio-btn" type="button" disabled={roster.loading} onclick={() => void roster.refresh()}>Retry</button></div>
    {/if}
    {#if roster.loadErrors.length > 0}
      <div class="banner warn" role="status" aria-label="Agent load errors">
        <strong>{roster.loadErrors.length} agent file{roster.loadErrors.length === 1 ? '' : 's'} failed to load</strong>
        <ul>
          {#each roster.loadErrors as le (le.path)}
            <li><code>{le.path}</code> — {le.message}</li>
          {/each}
        </ul>
      </div>
    {/if}

    {#if selected}
      <section class="detail" aria-labelledby="agent-details-title">
        <div class="profile-top">
          <AgentMark label={selected.display_name || selected.name} />
          <div class="profile-identity">
            <h2 id="agent-details-title" tabindex="-1" bind:this={detailHeading!}>{selected.display_name || selected.name}</h2>
            {#if selected.description}<p class="muted">{selected.description}</p>{/if}
            <p class="profile-availability"><span class="status-dot"></span> Available · {sessions.sessions.filter(s => s.agent === selected?.name && s.run === 'running').length} active run{sessions.sessions.filter(s => s.agent === selected?.name && s.run === 'running').length === 1 ? '' : 's'}</p>
          </div>
          <button type="button" class="studio-btn primary profile-chat" onclick={() => selected && onstartchat(selected)}><Plus size={16} /> New chat</button>
        </div>
        {#key selected.name}<AgentOverview agent={selected} {sessions} {onopenSession} {onconnectors} {onskills} {onmemory} onconfigure={(target) => void openEdit(selectedName, target)} />{/key}
        <div class="profile-management"><button type="button" class="studio-btn danger" onclick={(e) => selected && askDelete(selected, e.currentTarget)}>Delete agent</button></div>
      </section>
    {:else if !roster.loaded && !roster.unavailable}
      <p class="muted">Loading agents…</p>
    {:else if roster.wardAgents.length === 0 && !roster.unavailable}
      <div class="empty">
        <AgentMark label="Agent" />
        <h3>No agents yet</h3>
        <p class="muted">Create a reusable assistant with its own purpose, instructions and workspace.</p>
        <button type="button" class="studio-btn primary" onclick={openCreate}>Create your first agent</button>
      </div>
    {:else if roster.wardAgents.length > 0}
      <ul class="directory-list" aria-label="Configured agents" bind:this={rosterList!}>
        {#each roster.wardAgents as agent (agent.name)}
          <li class="directory-line">
            <button type="button" class="directory-row" data-agent={agent.name} aria-labelledby={`agent-name-${agent.name}${agent.description ? ` agent-purpose-${agent.name}` : ''}`} aria-describedby={`agent-meta-${agent.name}`} onclick={() => void openDetails(agent)}>
              <AgentMark label={agent.display_name || agent.name} />
              <span class="directory-label">
                <strong id={`agent-name-${agent.name}`}>{agent.display_name || agent.name}</strong>
                {#if agent.description}<span class="directory-description" id={`agent-purpose-${agent.name}`}>{agent.description}</span>{/if}
                <span class="directory-meta muted" id={`agent-meta-${agent.name}`}><code>${agent.name}</code>{#if agent.ward} · {agent.ward}{/if}{#if agent.model} · {agent.model}{/if}</span>
              </span>
              <ChevronRight size={16} />
            </button>
            <div class="row-actions">
              <button type="button" class="studio-btn" aria-label={`Chat with ${agent.display_name || agent.name}`} onclick={() => onstartchat(agent)}>New chat</button>
              <button type="button" class="studio-btn" aria-label={`Configure ${agent.display_name || agent.name}`} onclick={() => void openEdit(agent.name)}>Configure</button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

{#if deleting}
  <dialog bind:this={deleteDialog} class="confirm-card" role="alertdialog" aria-labelledby="del-agent-title" aria-describedby="del-agent-desc" oncancel={(e) => { e.preventDefault(); closeDelete(); }}>
    <h3 id="del-agent-title">Delete ${deleting.name}?</h3>
    <p id="del-agent-desc" class="muted">This removes <code>{deleting.name}.yaml</code> from disk. Existing sessions and workspace files stay untouched.</p>
    {#if deleteErr}<p role="alert">{deleteErr}</p>{/if}
    <div class="confirm-actions">
      <button type="button" class="cancel" disabled={deletingBusy} onclick={closeDelete}>Cancel</button>
      <button type="button" class="danger" disabled={deletingBusy} onclick={() => void confirmDelete()}>Delete agent</button>
    </div>
  </dialog>
{/if}

{#if showLocations}<WardLocations onclose={() => { showLocations = false; }} />{/if}

<style>
  .authoring-page { align-content: stretch; overflow: hidden; }
  .header-actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: var(--ds-space-2); }
  .banner { padding: var(--ds-space-3) var(--ds-space-4); border-radius: 8px; font-size: var(--ds-font-nav); display: grid; gap: var(--ds-space-1); }
  .banner.err { background: var(--ds-color-danger-soft); color: var(--ds-color-danger-text); }
  .banner.warn { border: 1px solid var(--ds-color-warning); background: var(--ds-color-surface); }
  .banner ul { margin: 0; padding-left: 1.2rem; display: grid; gap: 2px; }
  .empty { padding: var(--ds-space-8) var(--ds-space-4); text-align: center; display: grid; gap: var(--ds-space-3); justify-items: center; }
  .directory-page > :global(*) { width: min(100%, 864px); margin-inline: auto; }
  .directory-page .directory-list { border-inline: 0; border-radius: 0; background: transparent; }
  .directory-line .row-actions { padding-inline-end: var(--ds-space-2); }
  .directory-line .row-actions button { background: transparent; border-color: var(--ds-color-border); }
  .directory-line .row-actions button:hover { background: var(--ds-color-hover); }
  .workspace-page.profile-page { padding: var(--ds-space-8) var(--ds-space-6); }
  .profile-page .detail { width: min(100%, 864px); margin-inline: auto; padding: 0; gap: var(--ds-space-6); }
  .profile-top { display: flex; align-items: center; gap: var(--ds-space-3); }
  .profile-top :global(.agent-mark) { width: 53px; height: 53px; font-size: var(--ds-font-dialog); background: var(--ds-color-navigation-badge); color: var(--ds-color-navigation-badge-text); }
  .profile-identity { flex: 1; min-width: 0; }
  .profile-identity h2 { font-size: var(--ds-font-dialog); font-weight: var(--ds-weight-heading); margin: 0 0 var(--ds-space-1); }
  .profile-identity p { margin: 0; font-size: var(--ds-font-nav); }
  .profile-availability { display: flex; align-items: center; gap: var(--ds-space-1); padding-top: var(--ds-space-1); }
  .status-dot { width: 8px; height: 8px; border-radius: 50%; background: var(--ds-color-success); }
  .profile-chat { flex-shrink: 0; }
  .profile-management { display: flex; justify-content: flex-end; border-top: 1px solid var(--ds-color-border-subtle); padding-top: var(--ds-space-3); }
  @media (max-width: 600px) { .profile-top { flex-wrap: wrap; } .profile-chat { width: 100%; } .workspace-page.profile-page { padding: var(--ds-space-4); } }
  .detail { padding: var(--ds-space-4); display: grid; gap: var(--ds-space-3); overflow-wrap: anywhere; }
  @media (max-width: 43rem) {
    .directory-line { display: grid; gap: 0; padding-block-end: var(--ds-space-2); }
    .directory-line .row-actions { padding-inline-start: var(--ds-space-2); }
  }
  .row-actions { display: flex; gap: var(--ds-space-2); flex-shrink: 0; }
</style>
