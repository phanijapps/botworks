<script lang="ts">
  import { brand } from '../shared/brand.generated';
  import { tick } from 'svelte';
  import { X, Bot, BookOpen, Settings, Files, CalendarClock, Brain, Cable, MessageSquare, ChevronDown, Plus, Search, Pin, AlertTriangle, PanelLeft } from '@lucide/svelte';
  import AgentMark from '../shared/ui/AgentMark.svelte';
  import type { Sessions, SessionGroups } from '../entities/session/session.svelte';
  import type { AgentRoster } from '../entities/agent/agents.svelte';
  import type { AgentEntry, ConnectorSummary } from '../shared/api/client';

  let {
    sessions, roster, showChats = undefined, pinnedSessions = [], attentionConnectors = [], onsearch, creating = false, launchError = '', activeAgentName = '', rail = false, inDrawer = false, splitWidth = 0, ontoggle, onselect, onstartAgent, onnewchat, onagents, onskills, onsettings, onschedules, onmemory, onconnectors, onartifacts, artifactsEnabled=false, current = 'chat',
  }: {
    sessions: Sessions; roster?: AgentRoster; showChats?: boolean; pinnedSessions?: string[]; attentionConnectors?: ConnectorSummary[]; onsearch?: () => void; creating?: boolean; launchError?: string; activeAgentName?: string; rail?: boolean; inDrawer?: boolean; splitWidth?: number;
    /** The main area's view — the matching nav row is marked current (aria-current="page"). */
    current?: 'chat' | 'agents' | 'skills' | 'schedules' | 'memory' | 'connectors' | 'artifacts';
    onartifacts?: () => void; artifactsEnabled?: boolean;
    ontoggle: () => void;
    onselect: (id: string) => void;
    onstartAgent?: (agent: AgentEntry) => Promise<string | undefined>; onnewchat: (ward?: string) => Promise<string | undefined>; onagents?: () => void;
    onskills: () => void; onsettings: () => void; onschedules: () => void; onmemory: () => void; onconnectors: (id?: string) => void;
  } = $props();

  let choosing = $state(false);
  let chatActions = $state<HTMLDivElement>();
  let newChatButton = $state<HTMLButtonElement>();
  let agentChoices = $state<HTMLDivElement>();
  const choicesId = $derived(inDrawer ? 'new-chat-choices-drawer' : 'new-chat-choices');
  const agentsHeadingId = $derived(inDrawer ? 'drawer-agents-heading' : 'sidebar-agents-heading');
  const split = $derived(splitWidth > 0);
  const commandShortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl K';
  const groups = $derived<SessionGroups>(sessions.groups);
  const research = $derived(sessions.sessions.filter(s => s.type === 'research'));
  const working = $derived(research.filter(s => s.run === 'running'));
  const attention = $derived(research.filter(s => s.run !== 'running' && ['waiting', 'failed', 'partial'].includes(s.status)));
  const priorityIds = $derived(new Set([...working, ...attention].map(s => s.id)));
  const pinned = $derived(pinnedSessions.flatMap(id => research.filter(s => s.id === id && !priorityIds.has(id))));
  const recent = $derived(research.filter(s => !priorityIds.has(s.id) && !pinnedSessions.includes(s.id)).slice(0,5));
  const shortcutIds = $derived(new Set([...priorityIds, ...pinned.map(s => s.id), ...recent.map(s=>s.id)]));
  const wardDefault = $derived(sessions.active?.is_warden && roster?.wardAgents.find((agent) => agent.ward === sessions.active?.ward && agent.ward_default));
  let agentExpanded = $state<Record<string, boolean>>({});
  const knownAgentNames = $derived(new Set(roster?.wardAgents.map((agent) => agent.name) ?? []));
  const agentLabelCounts = $derived.by(() => {
    const counts = new Map<string, number>();
    for (const agent of roster?.wardAgents ?? []) {
      const label = agentName(agent);
      counts.set(label, (counts.get(label) ?? 0) + 1);
    }
    return counts;
  });
  const otherAgentConversations = $derived(
    [...groups.byAgent.entries()].filter(([agent]) => !knownAgentNames.has(agent)).flatMap(([, chats]) => chats),
  );

  function agentName(agent: AgentEntry): string {
    return agent.display_name?.trim() || agent.name;
  }

  function agentLabel(name: string, handle: string): string {
    return (agentLabelCounts.get(name) ?? 0) > 1 ? `${name} ($${handle})` : name;
  }

  function timeHint(iso: string): string {
    const ms = Date.now() - new Date(iso).getTime();
    if (Number.isNaN(ms)) return '';
    const mins = Math.floor(ms / 60_000);
    if (mins < 1) return 'now';
    if (mins < 60) return `${mins}m ago`;
    const hours = Math.floor(mins / 60);
    if (hours < 24) return `${hours}h ago`;
    return `${Math.floor(hours / 24)}d ago`;
  }
  // Rail tooltips (2.2): ONE fixed-position tooltip rendered outside the
  // scrolling list (the list clips overflow). Shows while the control is
  // hovered (hover-capable pointers) OR focused — tracked separately, so
  // the pointer leaving never hides a focused control's tooltip — and is
  // itself hoverable (WCAG 1.4.13: a short grace lets the pointer cross
  // the gap onto it). Escape dismisses it for that control until the
  // pointer leaves or the control blurs. The focused control names itself
  // (aria-label) and points at the tooltip (aria-describedby).
  const tipTexts = new Map<string, string>();
  // Each control's tooltip position, recorded when it was entered or
  // focused — the shown tooltip always sits by the control it describes,
  // also when the pointer leaves a hovered control and the FOCUSED one's
  // tooltip returns.
  let tipPos = $state(new Map<string, { x: number; y: number }>());
  let hoverKey = $state<string | null>(null);
  let focusKey = $state<string | null>(null);
  /** Controls whose tooltip Escape dismissed — until the pointer leaves them or they blur/re-focus. */
  let dismissed = $state(new Set<string>());
  let overTip = $state(false);
  let leaveTimer: ReturnType<typeof setTimeout> | null = null;
  // The shown tooltip: the hovered control's, else the focused control's —
  // whichever is not dismissed. Escape dismisses the SHOWN one; a second
  // Escape dismisses the next in line, never re-arming the first.
  const tipKey = $derived.by<string | null>(() => {
    if (hoverKey && !dismissed.has(hoverKey)) return hoverKey;
    if (focusKey && !dismissed.has(focusKey)) return focusKey;
    return null;
  });
  const tipAt = $derived(tipKey ? tipPos.get(tipKey) ?? null : null);
  function showTip(key: string, text: string, el: HTMLElement) {
    if (!rail) return;
    tipTexts.set(key, text);
    const r = el.getBoundingClientRect();
    tipPos.set(key, { x: r.right + 8, y: r.top + r.height / 2 });
  }
  function rearm(key: string) {
    if (!dismissed.has(key)) return;
    const next = new Set(dismissed);
    next.delete(key);
    dismissed = next;
  }
  function enterTip(key: string, text: string, el: HTMLElement) {
    if (leaveTimer !== null) { clearTimeout(leaveTimer); leaveTimer = null; }
    rearm(key);
    showTip(key, text, el);
    hoverKey = key;
  }
  function leaveTip(key: string) {
    // Grace period: the pointer may move onto the tooltip itself.
    if (leaveTimer !== null) clearTimeout(leaveTimer);
    leaveTimer = setTimeout(() => {
      leaveTimer = null;
      if (!overTip && hoverKey === key) { hoverKey = null; rearm(key); }
    }, 120);
  }
  function blurTip(key: string) {
    if (focusKey === key) focusKey = null;
    rearm(key);
  }
  // Escape dismisses a shown tooltip wherever focus is (WCAG 1.4.13) —
  // the listener lives on the window only while a tooltip is visible.
  $effect(() => {
    if (!tipKey) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      if (tipKey) dismissed = new Set([...dismissed, tipKey]);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });
  // Hide the tooltip when the rail is expanded.
  $effect(() => {
    if (!rail) {
      hoverKey = null; focusKey = null; dismissed = new Set(); overTip = false;
      if (leaveTimer !== null) { clearTimeout(leaveTimer); leaveTimer = null; }
    }
  });
  function tipAttrs(key: string, text: string) {
    if (!rail) return {};
    return {
      'aria-describedby': tipKey === key ? 'rail-tip' : undefined,
      onpointerenter: (e: PointerEvent) => {
        if (e.pointerType !== 'mouse') return;
        enterTip(key, text, e.currentTarget as HTMLElement);
      },
      onpointerleave: () => { if (hoverKey === key) leaveTip(key); },
      onfocus: (e: FocusEvent) => {
        rearm(key); showTip(key, text, e.currentTarget as HTMLElement); focusKey = key;
      },
      onblur: () => blurTip(key),
    };
  }

  async function toggleChatChoices() {
    if (creating) return;
    choosing = !choosing;
    if (!choosing) return;
    await tick();
    agentChoices?.querySelector('button')?.focus();
  }

  function closeChatChoices(event: PointerEvent | FocusEvent) {
    const next = event.type === 'focusout' ? (event as FocusEvent).relatedTarget : event.target;
    if (choosing && next instanceof Node && !chatActions?.contains(next)) choosing = false;
  }

  function onChoiceKey(event: KeyboardEvent) {
    if (!choosing || !chatActions?.contains(document.activeElement)) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      choosing = false;
      newChatButton?.focus();
      return;
    }
    const options = Array.from(agentChoices?.querySelectorAll('button') ?? []);
    const index = options.indexOf(document.activeElement as HTMLButtonElement);
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    event.preventDefault();
    const offset = event.key === 'ArrowDown' ? 1 : -1;
    const next = index === -1 ? (offset > 0 ? 0 : options.length - 1) : (index + offset + options.length) % options.length;
    options[next]?.focus();
  }

  async function startNewChat(launcher: HTMLButtonElement | undefined, agent?: AgentEntry, ward?: string) {
    if (creating) return;
    choosing = false;
    try {
      const owner = agent ? await onstartAgent?.(agent) : await onnewchat(ward);
      if (owner) agentExpanded[owner] = true;
    } finally {
      await tick();
      // Keep focus wherever the user navigated while the request was pending.
      if (launcher?.isConnected && document.activeElement === document.body) launcher.focus();
    }
  }
</script>


{#snippet mainNavigation()}
  <div class="nav-footer">
    {#if split || rail || current !== 'chat'}
      <button {...tipAttrs('chats', 'Chats')} class="nav-row" onclick={() => { if (rail) ontoggle(); onselect(sessions.activeId); }} aria-label="Chats" aria-current={current === 'chat' ? 'page' : undefined}><MessageSquare size={15} aria-hidden="true" /><span>Chats</span></button>
    {/if}
    {#if artifactsEnabled && onartifacts}<button {...tipAttrs('artifacts', 'Artifacts')} class="nav-row" onclick={onartifacts} aria-label="Artifacts" aria-current={current === 'artifacts' ? 'page' : undefined}><Files size={15} aria-hidden="true" /><span>Artifacts</span></button>{/if}
    {#if onagents}
      <button {...tipAttrs('agents', 'Agents')} class="nav-row" onclick={onagents} aria-label="Agents" aria-current={current === 'agents' ? 'page' : undefined} title={rail ? undefined : 'Agents'}><Bot size={15} aria-hidden="true" /><span>Agents</span></button>
    {/if}
    <button {...tipAttrs('skills', 'Skills')} class="nav-row" onclick={onskills} aria-label="Skills" aria-current={current === 'skills' ? 'page' : undefined} title={rail ? undefined : 'Skills'}><BookOpen size={15} aria-hidden="true" /><span>Skills</span></button>
    <button {...tipAttrs('schedules', 'Schedules')} class="nav-row" onclick={onschedules} aria-label="Schedules" aria-current={current === 'schedules' ? 'page' : undefined} title={rail ? undefined : 'Schedules'}><CalendarClock size={15} aria-hidden="true" /><span>Schedules</span></button>
    <button {...tipAttrs('memory', 'Memory')} class="nav-row" onclick={onmemory} aria-label="Memory" aria-current={current === 'memory' ? 'page' : undefined} title={rail ? undefined : 'Memory'}><Brain size={15} aria-hidden="true" /><span>Memory</span></button>
    <button {...tipAttrs('connectors', 'Connectors')} class="nav-row" onclick={() => onconnectors()} aria-label="Connectors" aria-current={current === 'connectors' ? 'page' : undefined} title={rail ? undefined : 'Connectors'}><Cable size={15} aria-hidden="true" /><span>Connectors</span></button>
    {#if !inDrawer}
      <button {...tipAttrs('navigation-toggle', rail ? 'Expand navigation' : 'Collapse navigation')} class="nav-row navigation-toggle" data-left-toggle onclick={ontoggle}
        aria-label={rail ? "Toggle left sidebar — Expand" : "Toggle left sidebar — Collapse"} aria-expanded={!rail} aria-controls="left-sidebar" title={rail ? undefined : 'Collapse navigation'}>
        <PanelLeft size={15} aria-hidden="true" /><span>{rail ? 'Expand' : 'Collapse'}</span>
      </button>
    {/if}
    <button {...tipAttrs('settings', 'Settings')} class="nav-row" onclick={onsettings} aria-label="Settings" title={rail ? undefined : 'Settings'}><Settings size={15} aria-hidden="true" /><span>Settings</span></button>
  </div>
{/snippet}

{#snippet agentConversation(chat: SessionGroups['unassigned'][number])}
  <li>
    <button class="session child" class:active={current === 'chat' && sessions.activeId === chat.id}
      aria-current={current === 'chat' && sessions.activeId === chat.id ? 'true' : undefined} onclick={() => onselect(chat.id)}>
      <MessageSquare size={14} aria-hidden="true" />
      <span class="meta"><span class="name">{chat.title || (chat.is_warden ? chat.ward : undefined) || 'New chat'}</span></span>
      {#if chat.run === 'running'}<span class="live-dot" role="img" aria-label="working"></span>{:else if pinnedSessions.includes(chat.id)}<Pin size={12} aria-label="pinned" />{/if}
    </button>
  </li>
{/snippet}

<nav class="sidebar" class:rail class:split class:destination-only={!(showChats ?? current === 'chat')} class:drawer={inDrawer} aria-label="Workspace navigation"
  style:grid-template-columns={split ? `${splitWidth}px minmax(0, 1fr)` : undefined}>
  <div class="brand-row">
    <span class="wordmark" aria-hidden="true">
      {#if inDrawer}<img class="drawer-brand-icon" src="/icon-192.png" alt="" width="28" height="28" />{/if}<span class="brand-mark">{brand.mark}</span><span class="brand-text">{brand.shortName}</span>
    </span>
    <span class="sr-only">{brand.name}</span>
    {#if inDrawer}
      <button class="icon-button collapse-left" onclick={ontoggle} aria-label="Close navigation" title="Close navigation"><X size={16} /></button>
    {/if}
  </div>

  {#if split}{@render mainNavigation()}{/if}
  {#if (showChats ?? current === 'chat') && !rail}
  <div class="conversation-sidebar" id={split ? 'left-sidebar' : undefined}>
    <div class="chat-tools">
      <p class="chat-title">Chats</p>
      {#if onsearch}<button class="search-shortcut" onclick={onsearch}><Search size={15} aria-hidden="true" /><span>Search anything</span><kbd>{commandShortcut}</kbd></button>{/if}
      {#if launchError}<p class="chat-launch-error" role="alert">{launchError}</p>{/if}
      <div class="chat-shortcuts" role="group" aria-label="Chat shortcuts">
        <div class="chat-actions" bind:this={chatActions!} onfocusout={closeChatChoices}>
          <button type="button" class="chat-shortcut new-chat-button" bind:this={newChatButton!}
            onclick={toggleChatChoices} aria-disabled={creating} aria-expanded={choosing} aria-controls={choosing ? choicesId : undefined}>
            <Plus size={15} aria-hidden="true" />
            <span>New chat</span>
            <span class="chat-agent-chevron"><ChevronDown size={14} aria-hidden="true" /></span>
          </button>
          {#if choosing}
            <div class="chat-agent-choices" id={choicesId} role="group" aria-label="Choose an agent" bind:this={agentChoices}>
              {#if groups.chat && sessions.activeId!==groups.chat.id}<button type="button" onclick={()=>{ choosing=false; onselect(groups.chat!.id); }}><MessageSquare size={15} /> Quick Chat</button>{/if}
              <button type="button" onclick={() => void startNewChat(newChatButton)}><MessageSquare size={15} aria-hidden="true" /> General chat</button>
              {#if wardDefault}
                <button type="button" onclick={() => void startNewChat(newChatButton, undefined, wardDefault ? wardDefault.ward : undefined)}>
                  <AgentMark label={agentName(wardDefault)} /><span class="choice-name">Use ward default · {agentName(wardDefault)}</span>
                </button>
              {/if}
              {#each roster?.wardAgents ?? [] as agent (agent.name)}
                {@const name = agentName(agent)}
                {@const label = agentLabel(name, agent.name)}
                <button type="button" onclick={() => void startNewChat(newChatButton, agent)} title={label}>
                  <AgentMark label={name} /><span class="choice-name">{label}<span class="sub"> · {agent.ward}</span></span>
                </button>
              {/each}
            </div>
          {/if}
        </div>
        {#if groups.chat && sessions.activeId === groups.chat.id}
          <button type="button" class="chat-shortcut quick-chat-button" aria-current={current === 'chat' && !activeAgentName && sessions.activeId === groups.chat.id ? 'true' : undefined} onclick={() => onselect(groups.chat!.id)}>
            <MessageSquare size={15} aria-hidden="true" /><span>Quick Chat</span>
          </button>
        {/if}
      </div>
    </div>
  <ul class="sessions" aria-label="Sessions">
    {#if working.length}
      <li><div class="group-label">Working <span>{working.length}</span></div><ul class="group" aria-label="Working">{#each working as chat (chat.id)}{@render agentConversation(chat)}{/each}</ul></li>
    {/if}
    {#if attention.length || attentionConnectors.length}
      <li><div class="group-label attention-heading">Needs attention <span>{attention.length + attentionConnectors.length}</span></div><ul class="group" aria-label="Needs attention">
        {#each attention as chat (chat.id)}{@render agentConversation(chat)}{/each}
        {#each attentionConnectors as connector (connector.id)}<li><button class="session child attention-connector" onclick={() => onconnectors(connector.id)}><AlertTriangle size={14} aria-hidden="true" /><span class="meta"><span class="name">{connector.label}</span></span></button></li>{/each}
      </ul></li>
    {/if}
    {#if pinned.length}
      <li><div class="group-label">Pinned</div><ul class="group" aria-label="Pinned conversations">{#each pinned as chat (chat.id)}{@render agentConversation(chat)}{/each}</ul></li>
    {/if}
    {#if recent.length}
      <li><div class="group-label">Recent</div><ul class="group" aria-label="Recent conversations">{#each recent as chat (chat.id)}{@render agentConversation(chat)}{/each}</ul></li>
    {/if}
    {#if !rail && roster}
      <li class="agents-group">
        <div class="group-label">
          <h2 id={agentsHeadingId}>Agents</h2>
          {#if onagents}
            <button type="button" class="group-action" onclick={onagents} aria-label="Manage agents" title="Manage agents">+</button>
          {/if}
        </div>
        <ul class="group" aria-labelledby={agentsHeadingId}>
          {#each roster.wardAgents as ag, ai (ag.name)}
            {@const chats = groups.byAgent.get(ag.name) ?? []}
            {@const expanded = agentExpanded[ag.name] ?? false}
            {@const name = agentName(ag)}
            {@const label = agentLabel(name, ag.name)}
            {@const historyId = `${inDrawer ? 'drawer' : 'sidebar'}-agent-history-${ag.name}`}
            <li>
              <div class="agent-row" class:with-launch={!!onstartAgent} class:active={activeAgentName === ag.name}>
                <button
                  type="button"
                  class="session agent-disclosure"
                  aria-label={`Chats with ${label}`}
                  title={label}
                  aria-expanded={expanded}
                  aria-controls={expanded ? historyId : undefined}
                  onclick={() => (agentExpanded[ag.name] = !expanded)}
                >
                  <AgentMark label={name} tone={ai} />
                  <span class="meta">
                    <span class="name">{label}</span>
                    {#if chats.length}
                      <span class="sub">{activeAgentName===ag.name ? 'Current chat' : 'Available'}</span>
                    {:else}
                      <span class="sub">Available</span>
                    {/if}
                  </span>
                </button>
                {#if onstartAgent}
                  <button type="button" class="icon-button agent-launch" aria-label={`New chat with ${label}`}
                    title={`New chat with ${label}`} aria-disabled={creating}
                    onclick={(event) => void startNewChat(event.currentTarget, ag)}>
                    <Plus size={15} aria-hidden="true" />
                  </button>
                {/if}
              </div>
              {#if expanded}
                {#if chats.length}
                  <ul class="group agent-conversations" id={historyId} aria-label={`Chats with ${label}`}>
                    {#each chats as chat (chat.id)}
                      {@render agentConversation(chat)}
                    {/each}
                  </ul>
                {:else}
                  <p class="empty agent-history-empty" id={historyId}>{chats.length ? 'Chats are listed above' : 'No chats yet'}</p>
                {/if}
              {/if}
            </li>
          {:else}
            <li class="empty">No ward agents yet</li>
          {/each}
        </ul>
      </li>
    {/if}

    {#if [...groups.unassigned, ...otherAgentConversations].some(chat => !shortcutIds.has(chat.id))}
    <li class="other-chats" aria-labelledby="other-chats"><p class="group-label" id="other-chats">Other chats</p>
    <ul class="group">
      {#each otherAgentConversations.filter(chat => !shortcutIds.has(chat.id)) as conversation (conversation.id)}
        {@render agentConversation(conversation)}
      {/each}
      {#each groups.unassigned.filter(chat => !shortcutIds.has(chat.id)) as s (s.id)}
        {@const title = s.title || (s.is_warden ? s.id.replace(/^ward-/, '') : `Chat ${s.id.slice(0, 8)}`)}
          <li>
            <button class="session" class:active={current === 'chat' && sessions.activeId === s.id} aria-current={current === 'chat' && sessions.activeId === s.id ? 'true' : undefined} onclick={() => onselect(s.id)} title={title}>
              <span class="meta"><span class="name">{title}</span><span class="sub">{timeHint(s.updated_at)}</span></span>
              {#if s.run === 'running'}<span class="live-dot" role="img" aria-label="working"></span>{/if}
            </button>
          </li>
      {/each}
    </ul></li>
    {/if}
  </ul>

  </div>
  {/if}

  {#if !split}{@render mainNavigation()}{/if}
  {#if rail && tipKey && tipAt}
    <span
      id="rail-tip"
      role="tooltip"
      class="rail-tip"
      style:left={`${tipAt.x}px`}
      style:top={`${tipAt.y}px`}
      onpointerenter={() => { overTip = true; if (leaveTimer !== null) { clearTimeout(leaveTimer); leaveTimer = null; } }}
      onpointerleave={() => { overTip = false; const key = hoverKey; hoverKey = null; if (key) rearm(key); }}
    >{tipTexts.get(tipKey) ?? ''}</span>
  {/if}
</nav>

<svelte:window onkeydown={onChoiceKey} onpointerdown={closeChatChoices} />

<style>
  .sidebar { background: var(--ds-color-rail-background); color: var(--ds-color-navigation-text); height: 100%; display: flex; flex-direction: column; padding: var(--ds-space-3) var(--ds-space-2); font-size: var(--ds-font-nav); min-height: 0; }
  .sidebar.split { display: grid; grid-template-rows: auto minmax(0, 1fr); padding: 0; }
  .split .brand-row { grid-area: 1 / 1; padding: var(--ds-space-3) var(--ds-space-4); }
  .split .nav-footer { grid-area: 2 / 1; display: flex; flex-direction: column; border: 0; padding: var(--ds-space-2); }
  .split .nav-footer .navigation-toggle { margin-block-start: auto; }
  .conversation-sidebar { display: flex; flex-direction: column; flex: 1; min-width: 0; min-height: 0; }
  .split .conversation-sidebar { grid-area: 1 / 2 / 3 / 3; background: var(--ds-color-index-background); border-inline: 1px solid var(--ds-color-workspace-outline); padding: var(--ds-space-3) var(--ds-space-2); }
  .chat-tools { display: grid; grid-template-columns: minmax(0, 1fr); padding: var(--ds-space-2); gap: var(--ds-space-3); }
  .search-shortcut { display: flex; align-items: center; width: 100%; gap: var(--ds-space-1); min-height: var(--ds-control-standard); border: 1px solid var(--ds-color-navigation-border); color: var(--ds-color-navigation-muted); padding: var(--ds-space-1) var(--ds-space-2); font-size: var(--ds-font-caption); border-radius: var(--ds-radius-control); text-align: start; }
  .search-shortcut span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .search-shortcut kbd { margin-inline-start: auto; white-space: nowrap; border: 1px solid var(--ds-color-navigation-border); border-radius: var(--ds-space-1); font-size: calc(var(--ds-font-caption) * .85); padding-inline: var(--ds-space-1); font-family: inherit; }
  .attention-connector :global(svg), .attention-heading { color: var(--ds-color-navigation-badge); }
  .chat-title { font-size: var(--ds-font-dialog); font-weight: var(--ds-weight-heading); letter-spacing: var(--ds-tracking-heading); }
  .chat-shortcuts { display: grid; grid-auto-rows: 1fr; gap: var(--ds-space-1); }
  .chat-actions { position: relative; min-width: 0; }
  .chat-shortcut {
    display: flex; align-items: center; gap: var(--ds-space-2); width: 100%; height: 100%; min-height: var(--ds-control-standard);
    padding: var(--ds-space-1) var(--ds-space-2); text-align: start; font-size: var(--ds-font-nav); font-weight: 500;
    border: 1px solid transparent; border-radius: var(--ds-radius-control);
  }
  .chat-shortcut > :global(svg) { flex: none; }
  .new-chat-button { background: var(--ds-color-surface-raised); border-color: var(--ds-color-workspace-outline); padding-block: 0; padding-inline-end: 0; }
  .chat-shortcut:hover, .new-chat-button[aria-expanded='true'], .quick-chat-button[aria-current='true'] { background: var(--ds-color-hover); }
  .quick-chat-button[aria-current='true'] { font-weight: var(--ds-weight-semibold); }
  .chat-agent-chevron { margin-inline-start: auto; align-self: stretch; display: grid; place-items: center; min-inline-size: var(--ds-control-standard); color: var(--ds-color-muted); }
  .chat-agent-choices { position: absolute; z-index: 24; inset: calc(100% + var(--ds-space-1)) 0 auto; display: grid; gap: 2px; max-block-size: min(18rem, 46vh); overflow: auto; padding: var(--ds-space-1); border: 1px solid var(--ds-color-index-border); border-radius: var(--ds-radius-control); background: var(--ds-color-index-background); color: var(--ds-color-index-text); box-shadow: var(--ds-shadow-popover); }
  .chat-agent-choices button { display: flex; align-items: center; gap: var(--ds-space-2); min-height: var(--ds-control-standard); padding: var(--ds-space-1) var(--ds-space-2); text-align: start; border-radius: var(--ds-radius-control); }
  .chat-agent-choices button:hover, .chat-agent-choices button:focus-visible { background: var(--ds-color-index-hover); }
  .chat-agent-choices .sub { color: var(--ds-color-index-muted); }
  .chat-agent-choices button:focus-visible { outline-offset: -2px; }
  .chat-agent-choices .choice-name { min-width: 0; overflow-wrap: anywhere; }
  .chat-agent-choices :global(.agent-mark) { width: 24px; height: 24px; font-size: var(--ds-font-caption); }
  .sidebar:not(.rail, .split) { border-inline-end: 1px solid var(--ds-color-workspace-outline); }
  .brand-row { display: flex; justify-content: space-between; align-items: center; min-height: var(--ds-control-standard); padding: 0 var(--ds-space-2); margin-bottom: var(--ds-space-2); }
  .brand-mark { display: none; }
  .rail .brand-mark { display: inline; }
  .wordmark { font-size: var(--ds-font-dialog); font-weight: 600; letter-spacing: -0.03em; }
  :is(.split, .destination-only) .wordmark { display: flex; align-items: center; font-size: 1.3rem; }
  .sessions { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; display: grid; gap: var(--ds-space-2); align-content: start; margin: 0; padding: 0; list-style: none; }
  .agent-row {
    display: grid; grid-template-columns: minmax(0, 1fr); align-items: center;
    margin-block: var(--ds-space-1); border-radius: var(--ds-radius-control);
  }
  .agent-row.with-launch { grid-template-columns: minmax(0, 1fr) auto; }
  .agent-row:focus-within { background: var(--ds-color-hover); }
  .agent-row.active { background: var(--ds-color-index-selected); }
  .session.agent-disclosure { min-inline-size: 0; background: transparent; border-radius: var(--ds-radius-control); }
  .icon-button.agent-launch { background: transparent; color: var(--ds-color-muted); margin-inline-end: var(--ds-space-1); }
  :is(.agent-disclosure, .agent-launch):focus-visible { outline-offset: calc(-1 * var(--ds-focus-width)); }
  :is(.new-chat-button, .agent-launch)[aria-disabled='true'] { cursor: not-allowed; }
  .chat-launch-error { margin: 0; padding: var(--ds-space-2); color: var(--ds-color-text); overflow-wrap: anywhere; }
  @media (hover: hover) and (pointer: fine) {
    .agent-row:not(:hover, :focus-within) .agent-launch { opacity: 0; pointer-events: none; }
  }
  .agent-row .name { font-weight: var(--ds-weight-semibold); }
  .group.agent-conversations { padding-inline-start: var(--ds-space-6); }
  .group { display: grid; gap: 2px; margin: 0; padding: 0; list-style: none; }
  .group-label { display: flex; align-items: center; justify-content: space-between; padding: var(--ds-space-3) var(--ds-space-2) var(--ds-space-1); color: var(--ds-color-muted); font-size: var(--ds-font-caption); font-weight: 600; text-transform: uppercase; letter-spacing: 0.06em; margin: 0; }
  .group-label h2 { font: inherit; margin: 0; }
  .group-action { display: inline-grid; place-items: center; width: 24px; height: 24px; border-radius: 4px; color: var(--ds-color-muted); font-size: 0.95rem; line-height: 1; }
  .group-action:hover { background: var(--ds-color-hover); color: var(--ds-color-text); }
  .session { display: flex; align-items: center; gap: var(--ds-space-2); width: 100%; text-align: left; padding: 6px var(--ds-space-2); min-height: var(--ds-control-standard); font-weight: 400; border-radius: 6px; cursor: pointer; border: 1px solid transparent; }
  .live-dot { width: 6px; height: 6px; border-radius: 50%; background: var(--ds-color-success); flex-shrink: 0; }
  .session.active { background: var(--ds-color-index-selected); }
  .session.active .name { font-weight: var(--ds-weight-semibold); }
  .meta { display: grid; gap: 1px; min-width: 0; flex: 1; }
  .name { font-size: var(--ds-font-nav); font-weight: 500; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .sub { font-size: var(--ds-font-caption); color: var(--ds-color-muted); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .empty { padding: var(--ds-space-1) var(--ds-space-2); font-size: var(--ds-font-caption); color: var(--ds-color-muted); margin: 0; list-style: none; }
  .agent-history-empty { padding-inline-start: var(--ds-space-8); }
  .session.child { min-height: 30px; padding: .2rem .5rem; }
  .session.child .name { font-size: calc(12px * var(--ds-type-scale)); }
  .nav-footer { display: grid; gap: 2px; padding-top: var(--ds-space-2); border-top: 1px solid var(--ds-color-border-subtle); }
  .nav-row { display: flex; align-items: center; gap: var(--ds-space-2); padding: 6px var(--ds-space-2); width: 100%; text-align: left; min-height: var(--ds-control-standard); border-radius: 6px; font-weight: 500; color: var(--ds-color-muted); }
  .destination-only .nav-footer { flex: 1; display: flex; flex-direction: column; border: 0; }
  :is(.destination-only, .split) .nav-row { min-height: var(--ds-control-standard); font-size: var(--ds-font-control); }
  .destination-only .navigation-toggle { margin-block-start: auto; }
  .drawer.destination-only .nav-row[aria-label='Settings'] { margin-block-start: auto; }
  .nav-row[aria-current='page'] {
    background: var(--ds-color-rail-selected);
    color: var(--ds-color-rail-selected-text);
    font-weight: var(--ds-weight-semibold);
  }
  .nav-row span, .session .meta { flex: 1; }
  @media (hover: hover) {
    .session:not(.agent-disclosure):hover, .agent-row:not(.active):hover { background: var(--ds-color-hover); }
    .agent-launch:not([aria-disabled='true']):hover { color: var(--ds-color-text); }
    .nav-row:not([aria-current]):hover { background: var(--ds-color-hover); color: var(--ds-color-text); }
  }

  .rail { padding: var(--ds-space-3) var(--ds-space-1); }
  .rail .brand-text, .rail .nav-row span { display: none; }
  .rail .brand-row { justify-content: center; padding: 0; }
  .rail .nav-footer { display: flex; flex: 1; flex-direction: column; }
  .rail .nav-row { justify-content: center; padding: var(--ds-space-2) 0; }
  .rail .nav-row[aria-current='page'] :global(svg) { stroke-width: 2.75; }
  .rail .navigation-toggle { margin-block-start: auto; }
  /* The rail tooltip: fixed (the list scrolls and clips); hoverable but never focusable. */
  /* The rail's tooltip is the NAVIGATION'S popover and wears its token family. It used to take
     --ds-color-surface + --ds-color-text, but inside the nav --ds-color-text is the pale navigation
     text: pale on a pale surface, 1.09:1 in the light scheme (axe, workspace-panels). */
  .rail-tip { position: fixed; transform: translateY(-50%); z-index: 20; cursor: default; max-width: min(20rem, 60vw); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding: 2px 8px; border-radius: 6px; border: 1px solid var(--ds-color-navigation-border); background: var(--ds-color-navigation-popover); color: var(--ds-color-navigation-text); font-size: 0.75rem; box-shadow: var(--ds-shadow-tooltip); }
  .sidebar {
    --ds-color-muted: var(--ds-color-navigation-muted);
    --ds-color-text: var(--ds-color-navigation-text);
    --ds-color-border: var(--ds-color-navigation-border);
    --ds-color-border-subtle: var(--ds-color-navigation-hover);
    --ds-color-hover: var(--ds-color-navigation-hover);
    --ds-color-surface: var(--ds-color-index-background);
    --ds-color-surface-raised: var(--ds-color-navigation-popover);
    --ds-color-focus: var(--ds-color-navigation-focus);
    --ds-color-agent-badge: var(--ds-color-navigation-badge);
    --ds-color-agent-badge-text: var(--ds-color-navigation-badge-text);
    --ds-color-success: var(--ds-color-navigation-success);
  }
  .brand-row:not(:has(.collapse-left)) {
    position: absolute; inline-size: 1px; block-size: 1px; min-block-size: 0;
    padding: 0; margin: -1px; overflow: hidden; clip-path: inset(50%);
  }
  .sidebar.split .nav-footer { padding-block-start: var(--ds-space-3); }
  .wordmark { font-size: var(--ds-font-nav); }
  :is(.split, .destination-only) .nav-row {
    display: grid; justify-items: center; gap: var(--ds-space-1); padding-inline: 0;
    min-block-size: 44px; font-size: var(--ds-font-caption); text-align: center;
  }
  .new-chat-button:hover { background: var(--ds-color-hover); }
  .group-label { text-transform: none; letter-spacing: 0; }
  .group.agent-conversations { padding-inline-start: var(--ds-space-2); }
  .drawer-brand-icon { width:28px;height:28px;flex:none; }
  .drawer .wordmark { display:flex;align-items:center;gap:8px; }
  .brand-row { padding-inline: var(--ds-space-1); }
  .wordmark { max-width: 100%; overflow-wrap: anywhere; }
  .sidebar.split { grid-template-rows:minmax(0,1fr); }
  .split .nav-footer { grid-area:1/1; padding:8px 5px; gap:6px; }
  .split .conversation-sidebar { grid-area:1/2; padding:16px 11px; border-inline-start:1px solid var(--ds-color-workspace-outline); border-inline-end:1px solid var(--ds-color-navigation-divider); color:var(--ds-color-index-text);
    --ds-color-text:var(--ds-color-index-text); --ds-color-muted:var(--ds-color-index-muted); --ds-color-hover:var(--ds-color-index-hover); --ds-color-navigation-muted:var(--ds-color-index-muted); --ds-color-navigation-border:var(--ds-color-index-border); --ds-color-focus:var(--ds-color-index-focus); --ds-color-success:var(--ds-color-index-success); --ds-color-surface-raised:var(--ds-color-work-surface); }
  .sidebar:is(.split, .destination-only):not(.drawer, .rail) .nav-footer .nav-row { min-height:49px;gap:3px;padding:6px 0;font-size:calc(10px * var(--ds-type-scale));color:var(--ds-color-navigation-muted);border-radius:7px; }
  .sidebar:is(.split, .destination-only):not(.drawer, .rail) .nav-footer .nav-row[aria-current=page]{color:var(--ds-color-rail-selected-text)}
  .sidebar:is(.split, .destination-only):not(.drawer, .rail) .nav-footer .nav-row :global(svg){width:20px;height:20px}
  .sidebar:not(.drawer) .nav-footer { min-height:0; overflow-y:auto; overflow-x:hidden; scrollbar-width:thin; }
  .sidebar:not(.drawer) .nav-footer .nav-row { flex-shrink:0; }
  .sidebar.destination-only:not(.drawer, .rail) { padding:0; }
  .sidebar.destination-only:not(.drawer, .rail) .nav-footer { padding:8px 5px; gap:6px; }
  .chat-tools { padding:0;gap:7px; }
  .chat-title { font-size:calc(22px * var(--ds-type-scale));font-weight:650;letter-spacing:-.03em;margin:0 3px 5px; }
  .search-shortcut { min-height:32px;padding:4px 7px;font-size:calc(12px * var(--ds-type-scale)); }
  .search-shortcut kbd { font-size:10px;border:0;padding:0; }
  .new-chat-button { background:var(--ds-color-index-new);min-height:32px; }
  .chat-shortcut,.session { font-size:calc(12px * var(--ds-type-scale));min-height:32px; }
  .name { font-size:calc(12px * var(--ds-type-scale)); }
  .sub { font-size:calc(10px * var(--ds-type-scale)); }
  .group-label { padding:15px 5px 5px; font-size:calc(10px * var(--ds-type-scale));text-transform:uppercase;letter-spacing:.05em; }
  .agent-row { margin:0; }
  .conversation-sidebar :global(.agent-mark){width:29px;height:29px;border-radius:8px}
  .session.child{padding:7px 8px;min-height:32px}
  .agent-row.active{background:transparent}
  .agent-row.active:focus-within{background:var(--ds-color-index-hover)}
  .agent-row .session{padding:6px 5px}
  @media(max-width:800px), (max-width:1000px) and (max-height:500px) {
    .sidebar.drawer {
      padding:12px 16px;overflow-y:auto;overscroll-behavior:contain;
      background:var(--ds-color-index-background);color:var(--ds-color-index-text);
      --ds-color-text:var(--ds-color-index-text);--ds-color-muted:var(--ds-color-index-muted);
      --ds-color-border:var(--ds-color-index-border);--ds-color-border-subtle:var(--ds-color-index-border);
      --ds-color-hover:var(--ds-color-index-hover);--ds-color-navigation-muted:var(--ds-color-index-muted);
      --ds-color-navigation-border:var(--ds-color-index-border);--ds-color-focus:var(--ds-color-index-focus);
      --ds-color-success:var(--ds-color-index-success);--ds-color-surface-raised:var(--ds-color-work-surface);
    }
    .drawer .brand-row { position:sticky;top:0;z-index:2;background:var(--ds-color-index-background); }
    .drawer .conversation-sidebar,.drawer .sessions { flex:1 0 auto;min-height:auto;overflow:visible; }
    .drawer .nav-footer { flex:none; }
    .drawer.destination-only .nav-row { display:flex;justify-items:start;justify-content:start;text-align:start;padding-inline:8px; }
    .drawer .nav-row[aria-current='page'] { color:var(--ds-color-rail-selected-text); }
    .drawer .group-action { width:44px;height:44px; }
    .drawer .conversation-sidebar .chat-shortcut,.drawer .session .name,.drawer .nav-row { font-size:14px; }
    .drawer .session .sub { font-size:12px; }
    .drawer .brand-row .icon-button { width:44px;height:44px; }
    .drawer :is(.session,.nav-row,.chat-shortcut,.search-shortcut) { min-height:44px; }
    .drawer .agent-launch { min-width:44px;min-height:44px;opacity:1;pointer-events:auto; }
    .drawer .chat-agent-choices { max-height:min(360px,45dvh);overflow:auto; }
  }
</style>
