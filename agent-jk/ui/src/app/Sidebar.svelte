<script lang="ts">
  import { PanelLeftClose, MessageSquare, Folder, FolderPlus, Settings, CalendarClock, FlaskConical, Brain } from '@lucide/svelte';
  import ResizeMenu from '../shared/ui/ResizeMenu.svelte';
  import { RESIZE_STEP } from '../shared/ui/sizing';
  import { LEFT } from './layout-rules';
  import WardPeek, { type PeekEntry } from './WardPeek.svelte';
  import { PEEK, initialPeek, peekPlace, reduce, type PeekEvent, type PeekState } from './rail-peek-rules';
  import type { Sessions, SessionGroups, WardGroup } from '../entities/session/session.svelte';

  let {
    sessions, rail = false, resizable = false, width = 0, onresize, ontoggle, onselect, onselectWard, onsettings, onschedules, onwards, onmemory, current = 'chat',
  }: {
    sessions: Sessions; rail?: boolean;
    /** The main area's view — the matching nav row is marked current (aria-current="page"). */
    current?: 'chat' | 'schedules' | 'wards' | 'memory';
    /** Docked and expanded: the brand row offers the resize menu (the single-pointer alternative to dragging the separator). */
    resizable?: boolean; width?: number; onresize?: (width: number) => void;
    ontoggle: () => void;
    onselect: (id: string) => void; onselectWard: (ward: string) => void;
    onsettings: () => void; onschedules: () => void; onwards: () => void; onmemory: () => void;
  } = $props();

  let creating = $state(false);

  const groups = $derived<SessionGroups>(sessions.groups);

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
  /** The rail shows wards only (D-U4): each icon is named by its ward
   *  and session count — the labels are hidden, so the name is explicit. */
  function railName(group: WardGroup): string {
    const n = group.sessions.length;
    return n ? `${group.ward} — ${n} session${n > 1 ? 's' : ''}` : `${group.ward} — start its warden`;
  }
  const running = (group: WardGroup) => group.sessions.some((s) => s.session.run === 'running');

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
  // The ward peek (rail-peek design.md): a second transient surface beside
  // the tooltip under the same rule — one at a time, dropped when the rail
  // goes away. The reducer decides (rail-peek-rules.ts); this file performs
  // its effects: two timers, one shared leave-cancel, focus.
  let peek = $state<PeekState>(initialPeek);
  /** The icon an intent or open peek is about: its rect places the flyout and it takes focus back. */
  let peekTrigger = $state<HTMLElement | null>(null);
  let intentTimer: ReturnType<typeof setTimeout> | null = null;
  let graceTimer: ReturnType<typeof setTimeout> | null = null;
  /** The open peek was opened by →: its first row takes focus on mount (a hover never moves focus). */
  let openedByKey = $state(false);
  let peekEl = $state<WardPeek | null>(null);
  /** The icon's viewport box — recorded when the peek opens, re-measured when the rail list scrolls (the peek follows its icon, like a tooltip; it never closes on a scroll). */
  let peekBox = $state<DOMRect | null>(null);
  function measureTrigger() {
    const r = peekTrigger?.getBoundingClientRect();
    if (r) peekBox = new DOMRect(r.x, r.y, r.width, r.height);
  }
  const peekGroup = $derived(peek.ward ? groups.wardBots.find((g) => g.ward === peek.ward) ?? null : null);
  // The shown tooltip: the hovered control's, else the focused control's —
  // whichever is not dismissed. Escape dismisses the SHOWN one; a second
  // Escape dismisses the next in line, never re-arming the first.
  const tipKey = $derived.by<string | null>(() => {
    if (peek.phase === 'open') return null; // ONE surface: the peek's header carries the name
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
  function clearPeekTimers() {
    if (intentTimer !== null) { clearTimeout(intentTimer); intentTimer = null; }
    if (graceTimer !== null) { clearTimeout(graceTimer); graceTimer = null; }
  }
  /** One cancel for both machines — the tooltip's grace and the peek's — so
   *  the pointer crossing icon → peek trips neither. */
  function cancelLeave() {
    if (leaveTimer !== null) { clearTimeout(leaveTimer); leaveTimer = null; }
    if (graceTimer !== null) { clearTimeout(graceTimer); graceTimer = null; }
  }
  /** Apply one event to the peek reducer and perform its effects. */
  function dispatch(e: PeekEvent) {
    const wardKey = peek.ward ? `ward:${peek.ward}` : null;
    const r = reduce(peek, e);
    const wasOpen = peek.phase === 'open';
    peek = r.state;
    if (!wasOpen && peek.phase === 'open') measureTrigger();
    for (const fx of r.effects) {
      switch (fx) {
        case 'start-intent':
          clearPeekTimers();
          openedByKey = false;
          intentTimer = setTimeout(() => { intentTimer = null; dispatch({ type: 'intent-elapsed' }); }, PEEK.intentMs);
          break;
        case 'cancel-intent':
          if (intentTimer !== null) { clearTimeout(intentTimer); intentTimer = null; }
          break;
        case 'start-grace':
          if (graceTimer !== null) clearTimeout(graceTimer);
          graceTimer = setTimeout(() => { graceTimer = null; dispatch({ type: 'grace-elapsed' }); }, PEEK.graceMs);
          break;
        case 'cancel-leave': cancelLeave(); break;
        case 'close': clearPeekTimers(); break;
        case 'focus-first': openedByKey = true; peekEl?.focusFirst(); break;
        case 'focus-icon': peekTrigger?.focus(); break;
        case 'dismiss-tooltip': if (wardKey) dismissed = new Set([...dismissed, wardKey]); break;
      }
    }
  }
  /** focusout of a ward <li>: where did focus go? Inside the li (icon ↔ peek) is not a leave;
   *  nowhere (WKWebView buttons take no focus on click) is never a close. */
  function liFocusOut(e: FocusEvent) {
    const to = e.relatedTarget as Node | null;
    if (to && (e.currentTarget as HTMLElement).contains(to)) return;
    dispatch({ type: 'focus-out', related: to ? 'outside' : 'none' });
  }
  function liFocusIn(e: FocusEvent) {
    dispatch({ type: 'focus-in', target: (e.target as HTMLElement).closest('.ward-peek') ? 'peek' : 'icon' });
  }
  // Escape dismisses a shown tooltip wherever focus is (WCAG 1.4.13) —
  // the listener lives on the window only while a tooltip is visible.
  $effect(() => {
    if (!tipKey && peek.phase === 'closed') return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      if (peek.phase !== 'closed') { dispatch({ type: 'escape' }); return; }
      if (tipKey) dismissed = new Set([...dismissed, tipKey]);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });
  // Leaving rail mode (a ward icon expands the sidebar) removes the
  // tooltip's anchors: drop it with them.
  $effect(() => {
    if (!rail) {
      hoverKey = null; focusKey = null; dismissed = new Set(); overTip = false;
      if (leaveTimer !== null) { clearTimeout(leaveTimer); leaveTimer = null; }
      clearPeekTimers(); peek = initialPeek; peekTrigger = null; peekBox = null; openedByKey = false;
    }
  });
  // The peeked ward left the roster: close.
  $effect(() => {
    if (peek.phase === 'open' && !peekGroup) dispatch({ type: 'rail-gone' });
  });
  function tipAttrs(key: string, text: string, ward?: string) {
    if (!rail) return {};
    return {
      'aria-describedby': tipKey === key ? 'rail-tip' : undefined,
      onpointerenter: (e: PointerEvent) => {
        if (e.pointerType !== 'mouse') return;
        enterTip(key, text, e.currentTarget as HTMLElement);
        if (ward) { peekTrigger = e.currentTarget as HTMLElement; dispatch({ type: 'pointer-enter', ward }); }
      },
      onpointerleave: () => { if (hoverKey === key) leaveTip(key); if (ward) dispatch({ type: 'pointer-leave' }); },
      onfocus: (e: FocusEvent) => {
        rearm(key); showTip(key, text, e.currentTarget as HTMLElement); focusKey = key;
        if (ward) { peekTrigger = e.currentTarget as HTMLElement; dispatch({ type: 'focus-in', target: 'icon' }); }
      },
      onblur: () => blurTip(key),
      // → on the focused icon opens the peek and moves focus in (the keyboard equivalent of hover).
      onkeydown: ward ? (e: KeyboardEvent) => {
        if (e.key === 'ArrowRight' && !e.defaultPrevented) { e.preventDefault(); peekTrigger = e.currentTarget as HTMLElement; dispatch({ type: 'arrow-right', ward }); }
      } : undefined,
    };
  }

  async function newResearch() {
    if (creating) return;
    creating = true;
    try {
      if (await sessions.newResearch()) {
        // Navigate to the fresh shell: the callback closes drawers,
        // switches the main view to the chat surface, and focuses it.
        onselect(sessions.activeId);
      }
    } finally {
      creating = false;
    }
  }
</script>

<nav class="sidebar" class:rail aria-label="Workspace navigation">
  <div class="brand-row">
    <span class="wordmark" aria-hidden="true">K<span class="brand-text">arta</span></span>
    <span class="sr-only">Karta</span>
    <div class="brand-actions">
      {#if resizable}
        <ResizeMenu label="Resize left sidebar" onnarrower={() => onresize?.(width - RESIZE_STEP)} onwider={() => onresize?.(width + RESIZE_STEP)} onreset={() => onresize?.(LEFT.default)} />
      {/if}
      <button class="icon-button collapse-left" onclick={ontoggle} aria-label="Collapse left sidebar" title="Collapse left sidebar"><PanelLeftClose size={18} /></button>
    </div>
  </div>

  <ul class="sessions" aria-label="Sessions" onscroll={() => { if (peek.phase === 'open') measureTrigger(); }}>
    <!-- Chat: the one persistent quick-chat session (expanded only) -->
    <li class="chat-group" aria-labelledby="chat-group"><p class="group-label" id="chat-group">Chat</p>
    <ul class="group">
      {#if groups.chat}
        <li>
          <button class="session" class:active={sessions.activeId === groups.chat.id} aria-current={sessions.activeId === groups.chat.id ? 'true' : undefined} onclick={() => onselect(groups.chat!.id)} title="Quick Chat — always here, lean mode">
            <span class="icon chat"><MessageSquare size={16} aria-hidden="true" /></span>
            <span class="meta"><span class="name">Quick Chat</span><span class="sub">Always here · lean mode</span></span>
          </button>
        </li>
      {/if}
    </ul></li>

    <!-- Ward Bots: ONE unique row per ward — select to expand its
         sessions and activate the last executed. In the rail the row is
         the ward's icon: it never claims to be expanded — activating it
         expands the sidebar and opens the ward. -->
    <li aria-labelledby="ward-group"><p class="group-label" id="ward-group">Ward Bots</p>
    <ul class="group">
      {#each groups.wardBots as group (group.ward)}
        <li onfocusin={liFocusIn} onfocusout={liFocusOut}>
{#snippet wardRow(entry: PeekEntry, titled: boolean)}
  <button
    class="session child"
    class:active={sessions.activeId === entry.session.id}
    aria-current={sessions.activeId === entry.session.id ? 'true' : undefined}
    onclick={() => { dispatch({ type: 'activate' }); onselect(entry.session.id); }}
    title={titled ? (entry.isWarden ? `${group.ward} warden` : (entry.session.title ?? entry.session.id)) : undefined}
  >
    <span class="meta">
      <span class="name">{entry.isWarden ? 'Warden' : (entry.session.title || entry.session.id.slice(0, 14))}</span>
      <span class="sub">{entry.session.run === 'running' ? '● working' : timeHint(entry.session.updated_at)}</span>
    </span>
  </button>
{/snippet}
{#snippet peekRow(entry: PeekEntry)}{@render wardRow(entry, false)}{/snippet}
          <!-- The rows: ONE snippet for the expanded block (titled) and the peek (no native title over the flyout). -->
          <button
            {...tipAttrs(`ward:${group.ward}`, railName(group), group.ward)}
            aria-haspopup={rail ? 'dialog' : undefined}
            class="session ward-row"
            class:active={sessions.activeWard === group.ward}
            aria-expanded={rail ? undefined : sessions.expandedWard === group.ward}
            aria-label={rail ? railName(group) : undefined}
            onclick={() => onselectWard(group.ward)}
            title={rail ? undefined : group.ward + (group.sessions.length ? ` — ${group.sessions.length} session(s)` : ' — start its warden')}
          >
            <span class="icon ward">
              <Folder size={16} aria-hidden="true" />
              {#if running(group) && rail}<span class="live-dot badge" role="img" aria-label="working"></span>{/if}
            </span>
            {#if !rail}
              <span class="meta">
                <span class="name">{group.ward}</span>
                <span class="sub">{group.sessions.length ? `${group.sessions.length} session${group.sessions.length > 1 ? 's' : ''} · ${timeHint(group.sessions[0].session.updated_at)}` : 'warden · tap to open'}</span>
              </span>
              {#if running(group)}
                <!-- Static indicator (WCAG 2.2.2): the status is its name; completion rides the polite live regions. -->
                <span class="live-dot" role="img" aria-label="working"></span>
              {/if}
              <span class="chev" aria-hidden="true">{sessions.expandedWard === group.ward ? '▾' : '▸'}</span>
            {/if}
          </button>
          {#if !rail && sessions.expandedWard === group.ward}
            <ul class="ward-sessions">
              {#each group.sessions as entry (entry.session.id)}
                <li>{@render wardRow(entry, true)}</li>
              {/each}
            </ul>
          {/if}
          <!-- The peek lives in the <li> (DOM order: Tab from the icon enters
               it) and is position: fixed — no ancestor here may create a
               containing block (the list only scrolls/clips). -->
          {#if rail && peek.phase === 'open' && peekGroup && peekGroup.ward === group.ward && peekBox}
            {@const box = peekBox}
            <WardPeek
              bind:this={peekEl}
              title={peekGroup.title}
              count={peekGroup.sessions.length}
              entries={peekGroup.sessions}
              place={peekPlace(box.top, box.bottom, window.innerHeight)}
              left={box.right + 8}
              {openedByKey}
              row={peekRow}
              onopen={() => { const ward = peekGroup.ward; dispatch({ type: 'activate' }); onselectWard(ward); }}
              onenter={() => dispatch({ type: 'peek-enter' })}
              onleave={() => dispatch({ type: 'peek-leave' })}
              onback={() => dispatch({ type: 'arrow-left' })}
              onforward={() => { const ward = peekGroup.ward; dispatch({ type: 'arrow-right', ward }); }}
            />
          {/if}
        </li>
      {:else}
        <li class="empty">No wards in the vault</li>
      {/each}
    </ul></li>

    <!-- Research: shell sessions without a ward (expanded only) -->
    <li class="research-group" aria-labelledby="research-group"><p class="group-label" id="research-group">Research</p>
    <ul class="group">
      {#each groups.research as s (s.id)}
        {#if s.id !== 'default'}
          <li>
            <button class="session" class:active={sessions.activeId === s.id} aria-current={sessions.activeId === s.id ? 'true' : undefined} onclick={() => onselect(s.id)} title={s.title ?? 'Research session'}>
              <span class="icon research"><FlaskConical size={16} aria-hidden="true" /></span>
              <span class="meta"><span class="name">{s.title ?? 'Research'}</span><span class="sub">Shell — no ward yet · {timeHint(s.updated_at)}</span></span>
            </button>
          </li>
        {/if}
      {:else}
        <li class="empty">No open research</li>
      {/each}
    </ul></li>
  </ul>

  <button {...tipAttrs('new', 'New Research')} class="new-research" onclick={() => void newResearch()} disabled={creating} aria-label="New Research" title={rail ? undefined : 'New Research'}>
    <FolderPlus size={14} aria-hidden="true" /><span class="brand-text">New Research</span>
  </button>

  <div class="nav-footer">
    <button {...tipAttrs('wards', 'Wards — your documented-knowledge vault')} class="nav-row" onclick={onwards} aria-label="Wards" aria-current={current === 'wards' ? 'page' : undefined} title={rail ? undefined : 'Wards — your documented-knowledge vault'}><Folder size={18} aria-hidden="true" /><span>Wards</span></button>
    <button {...tipAttrs('memory', 'Memory — what Alaya knows')} class="nav-row" onclick={onmemory} aria-label="Memory" aria-current={current === 'memory' ? 'page' : undefined} title={rail ? undefined : 'Memory — what Alaya knows'}><Brain size={18} aria-hidden="true" /><span>Memory</span></button>
    <button {...tipAttrs('schedules', 'Schedules')} class="nav-row" onclick={onschedules} aria-label="Schedules" aria-current={current === 'schedules' ? 'page' : undefined} title={rail ? undefined : 'Schedules'}><CalendarClock size={18} aria-hidden="true" /><span>Schedules</span></button>
    <button {...tipAttrs('settings', 'Settings')} class="nav-row" onclick={onsettings} aria-label="Settings" title={rail ? undefined : 'Settings'}><Settings size={18} aria-hidden="true" /><span>Settings</span></button>
  </div>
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

<style>
  .sidebar { background: var(--ds-color-sidebar); height: 100%; display: flex; flex-direction: column; padding: var(--ds-space-3) var(--ds-space-2); font-size: var(--ds-font-nav); min-height: 0; }
  .brand-row { display: flex; justify-content: space-between; align-items: center; min-height: 40px; padding: 0 var(--ds-space-2); margin-bottom: var(--ds-space-3); }
  .brand-actions { display: inline-flex; align-items: center; gap: var(--ds-space-1); }
  .rail .brand-actions { display: none; }
  .wordmark { font-size: 1.375rem; font-weight: 700; letter-spacing: -0.06em; }
  .sessions { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; display: grid; gap: var(--ds-space-2); align-content: start; margin: 0; padding: 0; list-style: none; }
  .group { display: grid; gap: 2px; margin: 0; padding: 0; list-style: none; }
  .group-label { display: flex; align-items: center; padding: var(--ds-space-3) var(--ds-space-2) var(--ds-space-1); color: var(--ds-color-muted); font-size: 0.68rem; text-transform: uppercase; letter-spacing: 0.08em; margin: 0; }
  .session { display: flex; align-items: center; gap: var(--ds-space-2); width: 100%; text-align: left; padding: var(--ds-space-2); min-height: 40px; font-weight: 400; border-radius: 8px; cursor: pointer; border: 1px solid transparent; }
  /* The monochrome light theme darkens any primary mix past AA for
   * the muted sub-line — the active row uses the hover surface plus an
   * inset accent stripe instead (opaque, contrast-safe). */
  .session.active { background: var(--ds-color-hover); box-shadow: inset 2px 0 0 var(--ds-color-primary); }
  .icon { position: relative; display: grid; place-items: center; width: 28px; height: 28px; border-radius: 8px; flex-shrink: 0; background: var(--ds-color-hover); border: 1px solid var(--ds-color-border); color: var(--ds-color-muted); }
  .icon.ward { color: var(--ds-color-success); border-color: color-mix(in oklch, var(--ds-color-success) 25%, transparent); }
  .icon.research { color: var(--ds-color-accent); border-color: color-mix(in oklch, var(--ds-color-accent) 25%, transparent); }
  .meta { display: grid; gap: 1px; min-width: 0; flex: 1; }
  .name { font-size: 0.82rem; font-weight: 500; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .sub { font-size: 0.68rem; color: var(--ds-color-muted); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .empty { padding: var(--ds-space-1) var(--ds-space-2); font-size: 0.72rem; color: var(--ds-color-muted); margin: 0; list-style: none; }
  .ward-row .chev { flex-shrink: 0; color: var(--ds-color-muted); font-size: .7rem; }
  /* A running ward: a STATIC marker (WCAG 2.2.2) — nothing blinks; the
   * name "working" is the status for assistive technology. */
  .live-dot { width: 8px; height: 8px; border-radius: 50%; background: var(--ds-color-success); flex-shrink: 0; }
  .ward-sessions { display: grid; gap: 2px; margin: 0 0 .15rem 1.05rem; padding: 0 0 0 .35rem; list-style: none; border-left: 1px solid var(--ds-color-border); }
  .session.child { min-height: 32px; padding: .25rem .5rem; }
  .session.child .name { font-size: .78rem; }
  .session.child .sub { font-size: .62rem; }
  .new-research { display: inline-flex; align-items: center; justify-content: center; gap: var(--ds-space-2); margin: var(--ds-space-2); padding: var(--ds-space-2); min-height: 36px; border-radius: 8px; border: 1px solid var(--ds-color-accent); background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); font-size: 0.8rem; font-weight: 500; cursor: pointer; }
  .nav-footer { display: grid; gap: var(--ds-space-1); padding-top: var(--ds-space-2); border-top: 1px solid var(--ds-color-border); }
  .nav-row { display: flex; align-items: center; gap: var(--ds-space-3); padding: var(--ds-space-2); width: 100%; text-align: left; min-height: 36px; font-weight: 500; color: var(--ds-color-muted); }
  .nav-row span, .session .meta { flex: 1; }
  /* Hover styling only on hover-capable pointers (a tap would latch it). */
  @media (hover: hover) {
    .session:hover { background: var(--ds-color-hover); }
    .nav-row:hover { background: var(--ds-color-hover); color: var(--ds-color-text); }
    .new-research:hover { background: var(--ds-color-accent); color: var(--ds-color-on-accent); }
  }
  .new-research:disabled { opacity: 0.5; cursor: wait; }

  /* The rail (48px track, 4px side padding, 1px border → 38px inner):
   * wards only, a 24px icon box with a 16px glyph, the running dot as
   * an OVERLAID badge on the box's corner. Labels are hidden — every
   * control carries an explicit name. */
  .rail { padding: var(--ds-space-3) var(--ds-space-1); }
  /* The peek is a DOM descendant of nav.rail (Tab order), so the rail's
   * label-hiding and centring rules stop at its edge: its rows are the
   * expanded block's rows. */
  .rail .brand-text, .rail .collapse-left, .rail .nav-row span, .rail .group-label, .rail .session:not(:global(.ward-peek) .session) .meta, .rail .empty, .rail .chat-group, .rail .research-group { display: none; }
  .rail .brand-row { justify-content: center; padding: 0; }
  .rail .nav-row, .rail .session:not(:global(.ward-peek) .session) { justify-content: center; padding: var(--ds-space-2) 0; }
  .rail .new-research { padding: var(--ds-space-2) 0; }
  .rail .icon { width: 24px; height: 24px; border-radius: 6px; }
  .rail .live-dot.badge { position: absolute; right: -3px; bottom: -3px; width: 8px; height: 8px; border: 2px solid var(--ds-color-sidebar); }
  /* The rail tooltip: fixed (the list scrolls and clips); hoverable but never focusable. */
  .rail-tip { position: fixed; transform: translateY(-50%); z-index: 20; cursor: default; max-width: min(20rem, 60vw); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; padding: 2px 8px; border-radius: 6px; border: 1px solid var(--ds-color-border); background: var(--ds-color-surface); color: var(--ds-color-text); font-size: 0.75rem; box-shadow: var(--ds-shadow-tooltip); }
</style>
