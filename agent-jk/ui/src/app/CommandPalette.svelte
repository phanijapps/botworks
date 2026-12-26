<script lang="ts">
  import { Search, MessageSquare, Bot, ArrowRight, X } from '@lucide/svelte';
  import { onMount } from 'svelte';
  import { listSkills, type Skill } from '../shared/api/client';
  import type { Sessions } from '../entities/session/session.svelte';
  import type { AgentRoster } from '../entities/agent/agents.svelte';
  import Modal from '../shared/ui/Modal.svelte';

  export type Destination = 'agents' | 'skills' | 'schedules' | 'memory' | 'connectors' | 'settings';
  let { sessions, roster, onclose, onselect, onagent, onskill, ondestination }: {
    sessions: Sessions; roster: AgentRoster; onclose: () => void;
    onselect: (id: string) => void; onagent: (name: string) => void; onskill: (name: string) => void;
    ondestination: (view: Destination) => void;
  } = $props();
  type Entry = { id: string; name: string; description?: string; kind: 'Chat' | 'Agent' | 'Page' | 'Skill'; run: () => void };
  let query = $state('');
  let skills = $state<Skill[]>([]);
  let results = $state<HTMLDivElement>();
  let input = $state<HTMLInputElement>();
  const pages: { id: Destination; name: string }[] = [
    { id: 'agents', name: 'Agents' }, { id: 'skills', name: 'Skills' },
    { id: 'schedules', name: 'Schedules' }, { id: 'memory', name: 'Memory' },
    { id: 'connectors', name: 'Connectors' }, { id: 'settings', name: 'Settings' },
  ];
  const entries = $derived.by<Entry[]>(() => {
    const all: Entry[] = [
      ...sessions.sessions.filter(s => s.type === 'research' || s.id === 'default').map(s => ({
        id: s.id, name: s.id === 'default' ? 'Quick Chat' : s.title || 'New chat',
        description: [s.agent, s.ward].filter(Boolean).join(' · '), kind: 'Chat' as const, run: () => onselect(s.id),
      })),
      ...roster.wardAgents.map(a => ({ id: a.name, name: a.display_name || a.name, description: a.description,
        kind: 'Agent' as const, run: () => onagent(a.name) })),
      ...pages.map(p => ({ id: p.id, name: p.name, kind: 'Page' as const, run: () => ondestination(p.id) })),
      ...skills.map(s => ({ id: s.name, name: s.name, description: s.description, kind: 'Skill' as const, run: () => onskill(s.name) })),
    ];
    const words = query.trim().toLocaleLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) return [...all.filter(e => e.kind === 'Chat').slice(0, 5), ...all.filter(e => e.kind === 'Agent').slice(0, 4), ...all.filter(e => e.kind === 'Page')];
    return all.filter(e => words.every(w => [e.name, e.id, e.description, e.kind].join(' ').toLocaleLowerCase().includes(w))).slice(0, 50);
  });
  onMount(() => {
    let alive = true;
    void listSkills().then(r => { if (alive) skills = r.skills; }).catch(() => {});
    input?.focus();
    return () => { alive = false; };
  });
  function choose(entry: Entry) { onclose(); entry.run(); }
  function keys(event: KeyboardEvent) {
    if (!['ArrowDown', 'ArrowUp', 'Enter'].includes(event.key)) return;
    const buttons = Array.from(results?.querySelectorAll('button') ?? []);
    if (!buttons.length) return;
    const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
    if (event.key === 'Enter') {
      if (document.activeElement === input) { event.preventDefault(); choose(entries[0]); }
      return;
    }
    event.preventDefault();
    buttons[(index + (event.key === 'ArrowDown' ? 1 : index < 0 ? 0 : -1) + buttons.length) % buttons.length]?.focus();
  }
</script>

<Modal label="Search workspace" kind="dialog" compact onclose={onclose}>
  <div class="palette" onkeydown={keys} role="presentation">
    <div class="search-head">
      <Search size={18} aria-hidden="true" />
      <input bind:this={input} bind:value={query} placeholder="Search agents, chats, skills, settings…" aria-label="Search workspace" />
      <button class="icon-button" aria-label="Close search" onclick={onclose}><X size={16} /></button>
    </div>
    <div class="search-results" bind:this={results}>
      {#if entries.length}
        {#each entries as entry (`${entry.kind}:${entry.id}`)}
          <button class="search-row" onclick={() => choose(entry)}>
            {#if entry.kind === 'Chat'}<MessageSquare size={16} />{:else if entry.kind === 'Agent'}<Bot size={16} />{:else}<ArrowRight size={16} />{/if}
            <span class="entry-name"><strong>{entry.name}</strong>{#if query && entry.description}<small>{entry.description}</small>{/if}</span>
            <span class="kind">{entry.kind}</span>
          </button>
        {/each}
      {:else}<p class="muted empty">No matching conversations, agents or destinations.</p>{/if}
    </div>
  </div>
</Modal>

<style>
  .palette { display: grid; min-width: 0; max-height: min(34rem, 82dvh); }
  .search-head { display: flex; align-items: center; gap: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border); padding: var(--ds-space-3) var(--ds-space-4); color: var(--ds-color-muted); }
  input { background: transparent; border: 0; flex: 1; width: 0; min-height: var(--ds-control-standard); color: var(--ds-color-text); font-size: var(--ds-font-control); }
  .search-results { overflow: auto; padding: var(--ds-space-2); }
  .search-row { display: flex; align-items: center; gap: var(--ds-space-3); width: 100%; text-align: start; min-height: var(--ds-control-primary); padding: var(--ds-space-2); border-radius: var(--ds-radius-control); }
  .search-row:hover, .search-row:focus-visible { background: var(--ds-color-hover); }
  .entry-name { display: grid; flex: 1; min-width: 0; }
  .entry-name strong, .entry-name small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  strong { font-weight: var(--ds-weight-medium); }
  small, .kind { color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  .empty { padding: var(--ds-space-4); }
</style>
