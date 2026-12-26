<script lang="ts">
  import { X, FolderOpen, Layers, Users, ListTree, Microscope, FileText } from '@lucide/svelte';
  import { getWard, type Ward } from '../shared/api/client';
  import type { Sessions } from '../entities/session/session.svelte';
  import WorkSteps from '../features/chat-stream/WorkSteps.svelte';
  import DelegationHandoff from '../features/chat-stream/DelegationHandoff.svelte';
  import { openDelegationTracker, parseCalls, taskGist } from '../features/chat-stream/steps';
  import { isDelegationTool, delegationTarget } from '../features/chat-stream/delegation';
  import { deriveContextUsage } from '../features/chat-stream/context-meter';
  import { deriveLive } from '../features/chat-stream/live-activity';
  import LiveNarration from '../features/chat-stream/LiveNarration.svelte';
  import type { DelegationPayload, Timeline } from '../shared/sse/timeline.svelte';
  import { analysisText, fmtTokens, isAnalysisKind } from '../entities/timeline-event/analysisText';
  import { fmtDuration } from '../entities/timeline-event/duration';
  import { PANEL_TABS, RIGHT, type PanelTab } from './layout-rules';
  import type { Layout } from './layout.svelte';
  import ResizeMenu from '../shared/ui/ResizeMenu.svelte';
  import { RESIZE_STEP } from '../shared/ui/sizing';

  // FSD note: the app layer composes features — importing the step view
  // here is app → features (allowed), not a cross-feature import.
  let { sessions, layout, resizable = false, onclose }: {
    sessions: Sessions; layout: Layout;
    /** Docked: the header offers the resize menu (the single-pointer alternative to dragging the separator). */
    resizable?: boolean; onclose: () => void;
  } = $props();

  // Tabs: Work (the tool history — the live one, default for research)
  // and Context (ward, skills, agents). The user's tab choice is a GLOBAL
  // preference in the layout store (G1 F7); the effective tab is the
  // preference, else the session-type default.
  const tab = $derived<PanelTab>(layout.tabFor(sessions.isResearch));
  function selectTab(next: PanelTab) {
    layout.setRightTab(next);
  }
  const tabEls: Record<PanelTab, HTMLButtonElement | undefined> = {} as Record<PanelTab, HTMLButtonElement | undefined>;
  /** APG tabs: ←/→ wrap, Home/End jump; activation follows focus. */
  function onTabKey(event: KeyboardEvent) {
    const idx = PANEL_TABS.indexOf(tab);
    let next: PanelTab | null = null;
    if (event.key === 'ArrowRight') next = PANEL_TABS[(idx + 1) % PANEL_TABS.length];
    else if (event.key === 'ArrowLeft') next = PANEL_TABS[(idx - 1 + PANEL_TABS.length) % PANEL_TABS.length];
    else if (event.key === 'Home') next = PANEL_TABS[0];
    else if (event.key === 'End') next = PANEL_TABS[PANEL_TABS.length - 1];
    if (!next) return;
    event.preventDefault();
    selectTab(next);
    tabEls[next]?.focus();
  }
  // The session's Timeline (SSE with durable replay): the Work tab
  // renders ward transitions (📁 entered / created / switched) —
  // hosting changes are events, not transcript rows, so they live only
  // here. ONE stream per active session, owned by the session entity and
  // shared with Chat (design G1 F4): closing this panel changes nothing
  // about the connection, reopening loses nothing.
  const live = $derived<Timeline>(sessions.timeline);
  const wardLines = $derived.by(() => {
    const out: { id: string; text: string }[] = [];
    for (const ev of live.events) {
      if (ev.kind === 'ward_entered' || ev.kind === 'ward_created') out.push({ id: ev.id, text: ev.text });
    }
    return out;
  });
  // Delegations as cards, live from the stream: one per child execution
  // (started carries agent + task; completed adds tokens, time, status).
  const delegations = $derived.by<DelegationCard[]>(() => {
    const byExec = new Map<string, DelegationCard>();
    for (const ev of [...live.handoffs, ...live.events]) {
      const d = ev.delegation;
      if (!d || !d.execution_id) continue;
      // A NEW object per frame (never mutate in place): downstream each
      // blocks key on identity, so an in-place `card.handoff = …` left the
      // rendered card stale until something else forced a re-render.
      const prev: DelegationCard = byExec.get(d.execution_id) ?? { execId: d.execution_id, agent: d.child_agent, task: d.task ?? '', status: 'running', tokensIn: 0, tokensOut: 0, durationMs: 0, at: Date.parse(ev.timestamp ?? '') || ev.receivedAt || 0 };
      const card: DelegationCard = ev.kind === 'delegation_started'
        ? { ...prev, agent: d.child_agent, task: d.task ?? prev.task }
        : ev.kind === 'delegation_completed'
          ? { ...prev, status: d.status || 'completed', tokensIn: d.tokens_in ?? 0, tokensOut: d.tokens_out ?? 0, durationMs: d.duration_ms ?? 0, handoff: d.handoff }
          : prev;
      byExec.set(d.execution_id, card);
    }
    // Replay shows the whole trail; the state surface fills what the
    // stream has not (a session opened after its runs).
    for (const e of sessions.executions) {
      if (e.role !== 'delegated') continue;
      if (!byExec.has(e.id)) byExec.set(e.id, { execId: e.id, agent: e.agent, task: '', status: e.status === 'running' ? 'running' : e.status, tokensIn: e.tokens_in, tokensOut: e.tokens_out, durationMs: e.started_at && e.finished_at ? Date.parse(e.finished_at) - Date.parse(e.started_at) : 0, at: Date.parse(e.started_at ?? '') || 0 });
    }
    return [...byExec.values()];
  });
  // Each delegation's tool mix, derived from the transcript rows that
  // carry the child's execution id.
  const toolMix = $derived.by(() => {
    const out = new Map<string, Map<string, number>>();
    for (const m of sessions.messages) {
      if (m.role !== 'tool' || !m.tool_name || !m.execution_id || !m.agent || m.agent === 'root') continue;
      const counts = out.get(m.execution_id) ?? new Map<string, number>();
      counts.set(m.tool_name, (counts.get(m.tool_name) ?? 0) + 1);
      out.set(m.execution_id, counts);
    }
    const rendered = new Map<string, string>();
    for (const [exec, counts] of out) {
      rendered.set(exec, [...counts.entries()].sort((a, b) => b[1] - a[1]).map(([t, n]) => `${t.replace(/^mcp_.*_/, '')} ×${n}`).join(' · '));
    }
    return rendered;
  });
  // The run footer: every execution's cost (root, analyst, children).
  const runCost = $derived.by(() => {
    const ex = sessions.executions;
    const sum = (k: 'tokens_in' | 'tokens_out') => ex.reduce((n, e) => n + (e[k] ?? 0), 0);
    const started = ex.length ? Math.min(...ex.map((e) => Date.parse(e.started_at))) : NaN;
    const finished = ex.filter((e) => e.finished_at).map((e) => Date.parse(e.finished_at ?? ''));
    const elapsed = Number.isNaN(started) || !finished.length ? 0 : Math.max(...finished) - started;
    return { tokensIn: sum('tokens_in'), tokensOut: sum('tokens_out'), delegations: ex.filter((e) => e.role === 'delegated').length, elapsedMs: elapsed, count: ex.length };
  });
  type DelegationCard = { execId: string; agent: string; task: string; status: string; tokensIn: number; tokensOut: number; durationMs: number; handoff?: DelegationPayload['handoff']; at: number };
  // The intent analyst's trail (analysis_started → one terminal event,
  // with the decision's cost) — the run's first observable steps.
  const analysisLines = $derived.by(() => {
    const out: { id: string; kind: string; text: string; at: number }[] = [];
    for (const ev of live.events) {
      if (!isAnalysisKind(ev.kind)) continue;
      const text = analysisText(ev);
      if (text) out.push({ id: ev.id, kind: ev.kind, text, at: Date.parse(ev.timestamp ?? '') || ev.receivedAt || 0 });
    }
    return out;
  });
  // The live turn's latest intent row (auto-opens in the step view).
  // Context usage per execution (root + children), folded from the live
  // timeline's engine lines; recomputed only when the events array changes.
  const contextUsage = $derived(deriveContextUsage(live.events));
  // The live rail: the model's narration and tool calls from FRAMES (ahead
  // of the transcript refresh), for whichever execution is live now.
  const liveActivity = $derived(deriveLive(live.events));
  // A run is live from the ENGINE's frames, not the roster (which lags a
  // send by up to its 4s refresh): the live reducer names the execution
  // from the first frame and clears it on the terminal frame. The roster's
  // flag stays as the fallback for a run whose stream has not reached us.
  const running = $derived(liveActivity.executionId !== '' || sessions.isRunning(sessions.activeId));
  // The agent name for the live execution (its most recent attributed frame).
  const liveAgentLabel = $derived.by<string | undefined>(() => {
    const exec = liveActivity.executionId;
    if (!exec) return undefined;
    for (let i = live.events.length - 1; i >= 0; i--) {
      const e = live.events[i];
      if (e.executionId === exec && e.agent) return e.agent;
    }
    return undefined;
  });
  const liveTurnId = $derived.by<string | undefined>(() => {
    if (!running) return undefined;
    for (let i = sessions.messages.length - 1; i >= 0; i--) {
      const m = sessions.messages[i];
      if (m.role === 'assistant' && m.tool_calls) return m.id;
    }
    return undefined;
  });

  let wardDetail = $state<Ward | null>(null);
  let wardLoadError = $state('');
  let wardGeneration = 0;

  // The active session's ward binding drives the ward card.
  const ward = $derived(sessions.activeWard);
  $effect(() => {
    const name = ward;
    wardDetail = null;
    wardLoadError = '';
    if (!name) return;
    // Generation guard: only the LATEST ward's response may land — a
    // slow earlier fetch must not overwrite the active card.
    const mine = ++wardGeneration;
    getWard(name)
      .then((w) => {
        if (mine !== wardGeneration) return;
        if (w) wardDetail = w;
        else wardLoadError = `Ward ${name} is no longer in the vault.`;
      })
      .catch(() => {
        if (mine !== wardGeneration) return;
        wardLoadError = 'Ward detail unavailable.';
      });
  });

  // Provisioned skills come from the SESSION STATE surface (the latest
  // intent analysis); the delegation roster derives from the transcript
  // (delegate tool-call intents name the agents that actually ran).
  const analysis = $derived<Record<string, any> | null>(
    sessions.analysis as Record<string, any> | null,
  );
  const skills = $derived<string[]>((analysis?.recommended_skills as string[]) ?? []);
  // Deliverables: the files the session's delegations actually wrote, from
  // the host-verified artifact receipts on their handoffs (WRITE_OBSERVED
  // = the run wrote it; PRESENT = it exists). The ward layout only indexes
  // structure, not the run's output, so it is not the source.
  const deliverables = $derived.by<{ path: string; state: string }[]>(() => {
    const by = new Map<string, string>();
    for (const d of delegations) {
      for (const a of d.handoff?.artifacts ?? []) {
        // A deliverable is a file the run WROTE, or one at a path under a
        // ward directory. A bare "present" name with no directory is the
        // receipt regex matching prose (e.g. `matplotlib.use(...)`) and is
        // not a deliverable. (The receipt-side fix belongs with the
        // handoff change.)
        if (!a.path) continue;
        if (a.state !== 'WRITE_OBSERVED' && !a.path.includes('/')) continue;
        // A write observed anywhere wins over bare presence.
        if (by.get(a.path) !== 'WRITE_OBSERVED') by.set(a.path, a.state);
      }
    }
    return [...by.entries()].map(([path, state]) => ({ path, state })).sort((x, y) => x.path.localeCompare(y.path));
  });
  const agents = $derived.by<{ agent: string; task: string; gist: string }[]>(() => {
    const out: { agent: string; task: string; gist: string }[] = [];
    for (const m of sessions.messages) {
      if (m.role !== 'assistant' || !m.tool_calls) continue;
      try {
        const calls = JSON.parse(m.tool_calls) as Array<{ function?: { name?: string; arguments?: string } }>;
        for (const c of calls) {
          const fn = c.function;
          if (!fn || !isDelegationTool(fn.name)) continue;
          try {
            const args = JSON.parse(fn.arguments ?? '{}') as { agent?: string; task?: string };
            const agent = delegationTarget(fn.name ?? '', args);
            if (agent) out.push({ agent, task: args.task ?? '', gist: taskGist(args.task ?? '', 110) });
          } catch { /* skip malformed */ }
        }
      } catch { /* skip malformed */ }
    }
    return out;
  });

  // Agents grouped by name: "writing-agent ×2", one expandable brief each —
  // the old list repeated the same truncated brief once per delegation.
  const agentSummary = $derived.by<{ groups: { agent: string; count: number; task: string }[]; total: number }>(() => {
    const by = new Map<string, { agent: string; count: number; task: string }>();
    for (const a of agents) {
      const g = by.get(a.agent);
      if (g) g.count++;
      else by.set(a.agent, { agent: a.agent, count: 1, task: a.task });
    }
    return { groups: [...by.values()], total: agents.length };
  });

  // Work turns: rows split at USER rows; a user row right after a
  // delegate intent is the child's injected context (absorbed).
  type WorkTurn = { key: string; user: import('../shared/api/client').ChatMessage | null; rows: import('../shared/api/client').ChatMessage[]; live: boolean; liveTurnId?: string };
  const workTurns = $derived.by<WorkTurn[]>(() => {
    const out: WorkTurn[] = [];
    let cur: WorkTurn | null = null;
    // Same open-delegation rule as the thread: a child's context row and
    // a mid-delegation report never break the turn.
    let open = openDelegationTracker();
    for (const m of sessions.messages) {
      if (m.role === 'user') {
        const isChildContext = (!!m.agent && m.agent !== 'root') || open.size > 0;
        if (cur && isChildContext) {
          cur.rows.push(m);
          continue;
        }
        cur = { key: m.id, user: m, rows: [], live: false };
        open = openDelegationTracker();
        out.push(cur);
        continue;
      }
      if (!cur) continue;
      if (m.role === 'assistant' && m.tool_calls) open.openIntent(parseCalls(m));
      if (m.role === 'tool' && isDelegationTool(m.tool_name)) open.closeResult(m);
      if (m.role === 'assistant' && !m.tool_calls && (m.content || '').trim() !== '' && open.size === 0) continue; // the ANSWER stays in the chat
      cur.rows.push(m);
    }
    if (out.length) out[out.length - 1].live = running;
    // The FIRST model call of a live turn can run for a minute with no
    // assistant row persisted yet — the transcript has nothing to show, so
    // the work panel would sit on the previous turn's steps with no live
    // row and no context meter. Synthesize one from the live timeline: a
    // root step carrying the engine's latest line, which is exactly what
    // the meter reads. It vanishes once the real assistant row lands.
    const last = out[out.length - 1];
    if (running && last && last.live && !last.rows.some((r) => r.role === 'assistant')) {
      // Walk back to the run's own events: the session frame names the
      // execution, the latest step/tool frame is the live row's content.
      let rootExec: string | undefined;
      let ev: typeof live.events[number] | undefined;
      for (let i = live.events.length - 1; i >= 0; i--) {
        const e = live.events[i];
        if (ev === undefined && (e.kind === 'agent_step' || e.kind === 'tool_call')) ev = e;
        if (e.kind === 'session' && e.executionId) { rootExec = e.executionId; if (ev) break; }
      }
      if (ev) {
        last.rows = [{
          id: `live-${ev.id}`,
          execution_id: ev.executionId ?? rootExec ?? '',
          role: 'assistant',
          agent: ev.agent || 'root',
          content: '',
          reasoning: ev.kind === 'agent_step' && !ev.text.startsWith('engine:') ? ev.text : '',
          tool_calls: '',
          created_at: new Date().toISOString(),
          seq: -1,
        } as unknown as import('../shared/api/client').ChatMessage];
        last.liveTurnId = last.rows[0].id;
      }
    }
    return out;
  });

  // Analysis lines and delegations belong to the TURN they happened in:
  // the latest turn whose user row precedes them in time. Rendered inside
  // that turn, they collapse with it instead of piling up at the bottom.
  const turnStarts = $derived(workTurns.map((t) => ({ key: t.key, at: t.user?.created_at ? Date.parse(t.user.created_at) : 0 })));
  function turnKeyFor(at: number): string | undefined {
    let best: { key: string; at: number } | undefined;
    for (const t of turnStarts) if (t.at <= at && (!best || t.at > best.at)) best = t;
    return best?.key;
  }
  const analysisByTurn = $derived.by<Record<string, typeof analysisLines>>(() => {
    const out: Record<string, typeof analysisLines> = {};
    for (const a of analysisLines) { const k = turnKeyFor(a.at); if (k) (out[k] ??= []).push(a); }
    return out;
  });
  const delegationsByTurn = $derived.by<Record<string, DelegationCard[]>>(() => {
    const out: Record<string, DelegationCard[]> = {};
    for (const d of delegations) { const k = turnKeyFor(d.at) ?? turnStarts[turnStarts.length - 1]?.key; if (k) (out[k] ??= []).push(d); }
    return out;
  });

  // Newest turn first: "now" leads, the past follows and collapses.
  const turnsNewestFirst = $derived([...workTurns].reverse());
  // A turn's step count for its collapsed summary (from its rows).
  function turnStepCount(rows: import('../shared/api/client').ChatMessage[]): number {
    let n = 0;
    for (const m of rows) if (m.role === 'assistant' && m.tool_calls) n += JSON.parse(m.tool_calls).length;
    return n;
  }
  // The session's last outcome, for the idle "Now" card: the most recent
  // terminal root execution + what it produced.
  const lastResult = $derived.by<null | { status: string; at: string; tokensIn: number; tokensOut: number; delegations: number }>(() => {
    const roots = sessions.executions.filter((e) => e.role === 'root' && e.finished_at);
    if (!roots.length) return null;
    const r = roots[roots.length - 1];
    const delegated = sessions.executions.filter((e) => e.role === 'delegated').length;
    return { status: r.status, at: r.finished_at ?? '', tokensIn: r.tokens_in ?? 0, tokensOut: r.tokens_out ?? 0, delegations: delegated };
  });

  /** Render the ward's layout node ids as a compact tree list. */
  function layoutLines(node: unknown, depth: number, out: string[]): void {
    if (!node || typeof node !== 'object' || out.length > 24) return;
    const n = node as { id?: string; kind?: string; children?: unknown[] };
    const label = n.id ?? (n.kind === 'directory' ? '·' : 'file');
    out.push(`${'  '.repeat(depth)}${n.kind === 'directory' ? '▸' : '·'} ${label}`);
    for (const child of n.children ?? []) layoutLines(child, depth + 1, out);
  }
  const wardLayout = $derived.by(() => {
    if (!wardDetail?.layout) return [];
    const out: string[] = [];
    layoutLines(wardDetail.layout, 0, out);
    return out;
  });
</script>

<aside class="context" aria-label="Session context">
  <header>
    <!-- svelte-ignore a11y_interactive_supports_focus -->
    <!-- (the tablist itself is not focusable: the tabs carry a roving tabindex) -->
    <div class="tabs" role="tablist" aria-label="Session panel" onkeydown={onTabKey}>
      {#each PANEL_TABS as t (t)}
        <!-- A STABLE accessible name: without an explicit label the name is
             computed from the content, and the live badge ("working")
             polluted it — "Work working" to a screen reader, and
             unmatchable by name (2026-12-02). Liveness is STATE, announced
             by the thread's live card; the tab keeps its name. -->
        <button
          role="tab"
          id={`right-tab-${t}`}
          aria-label={t === 'work' ? 'Work' : 'Context'}
          aria-describedby={t === 'work' && running ? 'right-tab-work-live' : undefined}
          aria-selected={tab === t}
          tabindex={tab === t ? 0 : -1}
          class:active={tab === t}
          bind:this={tabEls[t]}
          onclick={() => selectTab(t)}
        >
          {#if t === 'work'}
            <ListTree size={13} aria-hidden="true" /> Work
            {#if running}
              <span class="live-dot" aria-hidden="true"></span>
              <!-- The live state, as a DESCRIPTION of the tab (not its
                   name): "Work, tab, working" — named state without
                   polluting the name (WCAG 2.2.2 stays: the dot is static). -->
              <span id="right-tab-work-live" class="sr-only">working</span>
            {/if}
          {:else}
            Context
          {/if}
        </button>
      {/each}
    </div>
    <div class="header-actions">
      {#if resizable}
        <ResizeMenu label="Resize right context panel" onnarrower={() => layout.setRightWidth(layout.view.rightW - RESIZE_STEP)} onwider={() => layout.setRightWidth(layout.view.rightW + RESIZE_STEP)} onreset={layout.resetRightWidth} />
      {/if}
      <button class="icon-button" onclick={onclose} aria-label="Close right sidebar"><X size={18} /></button>
    </div>
  </header>
  {#if tab === 'work'}
    <!-- The tool history: every turn's steps (friendly verbs, folded
         detail), grouped under the user message that started them. The
         expanded-step keys live in the layout store (right above this
         view), so a remount loses nothing. -->
    <div class="context-body work" id="right-panel-work" role="tabpanel" aria-label="Work" tabindex="0">
      {#if running}<LiveNarration activity={liveActivity} agentLabel={liveAgentLabel} />{/if}
      {#if sessions.messages.length === 0 && !running}
        <p class="muted small">No work yet — send a research question and the steps appear here as the run works.</p>
      {:else}
        <!-- IDLE: the last outcome leads, with the way forward. -->
        {#if !running && lastResult}
          <section class="now-card" aria-label="Last result">
            <p class="now-head"><span class="now-dot done" aria-hidden="true"></span> <strong>{lastResult.status}</strong> <span class="muted">· {new Date(lastResult.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span></p>
            <p class="now-fig">{fmtTokens(lastResult.tokensIn)} prompt · {fmtTokens(lastResult.tokensOut)} completion{lastResult.delegations ? ` · ${lastResult.delegations} delegation${lastResult.delegations > 1 ? 's' : ''}` : ''}</p>
            <p class="now-hint muted">Send a message to continue from here — the ward keeps every result.</p>
          </section>
        {/if}
        {#each turnsNewestFirst as turn, i (turn.key)}
          {@const aLines = analysisByTurn[turn.key] ?? []}
          {@const dCards = delegationsByTurn[turn.key] ?? []}
          {@const isOpen = turn.live || i === 0}
          <!-- Every turn is a native disclosure: the live / latest one open,
               earlier ones one line. Its analysis, steps and delegations
               live INSIDE it, so the past collapses as a unit. -->
          <details class="work-turn" name="session-turns" open={isOpen} aria-label={turn.live ? 'Current turn' : 'Turn'}>
            <summary>
              {#if turn.live}<span class="live-dot" aria-hidden="true"></span>{/if}
              <span class="turn-gist" title={turn.user?.content ?? ''}>{(turn.user?.content ?? 'Turn').replace(/\s+/g, ' ').slice(0, 80)}</span>
              <span class="turn-meta muted">{turnStepCount(turn.rows)} steps{dCards.length ? ` · ${dCards.length} delegation${dCards.length > 1 ? 's' : ''}` : ''}</span>
            </summary>
            <div class="turn-body">
              {#if aLines.length}
                <section class="analysis" aria-label="Task analysis">
                  {#each aLines as a (a.id)}
                    <p class="ward-line analysis-line" class:failed={a.kind === 'analysis_failed'}><Microscope size={12} aria-hidden="true" /> {a.text}</p>
                  {/each}
                </section>
              {/if}
              <WorkSteps messages={turn.rows} liveTurnId={turn.live ? (turn.liveTurnId ?? liveTurnId) : undefined} usage={contextUsage} bind:open={layout.right.expandedSteps} bind:autoOpened={layout.right.autoOpened} />
              {#if dCards.length}
                <section class="delegations" aria-label="Delegations">
                  {#each dCards as d (d.execId)}
                    <div class="delegation-card" role="group" aria-label={`Delegation ${d.agent}`} class:running={d.status === 'running'} class:failed={d.status === 'failed' || d.status === 'cancelled'}>
                      <span class="del-agent">{d.agent}</span>
                      {#if d.task}<span class="del-task" title={d.task}>{taskGist(d.task, 90)}</span>{/if}
                      <span class="del-cost">
                        {#if d.status === 'running'}<span class="pulse" aria-hidden="true"></span>{/if}
                        <span role="status" aria-live="polite">{d.status}</span>
                        {#if d.tokensIn || d.tokensOut} · {fmtTokens(d.tokensIn)} → {fmtTokens(d.tokensOut)}{/if}
                        {#if d.durationMs} · {fmtDuration(d.durationMs)}{/if}
                      </span>
                      {#if toolMix.get(d.execId)}<span class="del-tools">{toolMix.get(d.execId)}</span>{/if}
                      {#if d.handoff}<DelegationHandoff handoff={d.handoff} />{/if}
                    </div>
                  {/each}
                </section>
              {/if}
              {#if wardLines.length && i === 0}
                <section class="ward-lines" aria-label="Ward transitions">
                  {#each wardLines as w (w.id)}
                    <p class="ward-line"><FolderOpen size={12} aria-hidden="true" /> {w.text}</p>
                  {/each}
                </section>
              {/if}
            </div>
          </details>
        {/each}
        {#if runCost.count > 1 || runCost.tokensIn}
          <footer class="run-foot" aria-label="Run cost">
            <!-- Totals are per SESSION: the root execution is one per session
                 and accumulates tokens across its runs. -->
            <span>Session: {fmtTokens(runCost.tokensIn)} prompt · {fmtTokens(runCost.tokensOut)} completion tokens{runCost.delegations ? ` · ${runCost.delegations} delegation${runCost.delegations > 1 ? 's' : ''}` : ''}{runCost.elapsedMs ? ` · ${fmtDuration(runCost.elapsedMs)}` : ''}</span>
            <details class="run-breakdown">
              <summary>Per execution</summary>
              <ul>
                {#each sessions.executions as e (e.id)}
                  <li><span class="be-role">{e.role}</span> {e.agent} · {fmtTokens(e.tokens_in)} → {fmtTokens(e.tokens_out)}{e.started_at && e.finished_at ? ` · ${fmtDuration(Date.parse(e.finished_at) - Date.parse(e.started_at))}` : ''} · {e.status}</li>
                {/each}
              </ul>
            </details>
          </footer>
        {/if}
      {/if}
    </div>
  {:else}
  <div class="context-body" id="right-panel-context" role="tabpanel" aria-label="Context" tabindex="0">
    <!-- SESSION: what this session is working in, who worked on it, and
         what it produced. Every row answers a question the user has; the
         old file tree and repeated briefs answered none. -->
    {#if ward}
      <section class="ctx-section" aria-label="Ward">
        <p class="ctx-title"><FolderOpen size={12} aria-hidden="true" /> Ward</p>
        {#if wardDetail}
          <div class="ward-card">
            <p class="name"><a class="ward-link" href="/?view=memory&ward={encodeURIComponent(wardDetail.name)}" title="Open this ward">{wardDetail.name}</a></p>
            <p class="type">{wardDetail.archetype} archetype · lint {wardDetail.lint_status}{wardDetail.last_used ? ` · used ${new Date(wardDetail.last_used).toLocaleDateString([], { month: 'short', day: 'numeric' })}` : ''}</p>
            {#if wardDetail.description}<p class="desc">{wardDetail.description}</p>{/if}
            {#if wardDetail.canonical_title}<p class="canonical">{wardDetail.canonical_title}</p>{/if}
            {#if deliverables.length}
              <div class="deliverables" aria-label="Deliverables">
                <p class="del-title muted">Deliverables <span class="del-note">· files this session wrote</span></p>
                {#each deliverables as d (d.path)}
                  <p class="del-file" class:missing={d.state === 'MISSING'} title={d.state === 'WRITE_OBSERVED' ? 'Written by this session' : d.state === 'PRESENT' ? 'Present in the ward' : d.state}><FileText size={11} aria-hidden="true" /> {d.path}</p>
                {/each}
              </div>
            {/if}
          </div>
        {:else if wardLoadError}
          <p class="muted small">{wardLoadError}</p>
        {:else}
          <p class="muted small">Loading ward…</p>
        {/if}
      </section>
    {:else if sessions.isResearch}
      <section class="ctx-section" aria-label="Ward">
        <p class="ctx-title"><FolderOpen size={12} aria-hidden="true" /> Ward</p>
        <p class="muted small">No ward yet — the agent enters one when the research calls for it.</p>
      </section>
    {/if}
    {#if skills.length}
      <section class="ctx-section" aria-label="Skills">
        <p class="ctx-title"><Layers size={12} aria-hidden="true" /> Skills in use</p>
        {#each skills as s (s)}
          <p class="ctx-row"><span class="dot agent" aria-hidden="true"></span> {s}</p>
        {/each}
      </section>
    {/if}
    <section class="ctx-section" aria-label="Agents">
      <p class="ctx-title"><Users size={12} aria-hidden="true" /> Agents <span class="muted">· {agents.length ? agentSummary.total : 'none yet'}</span></p>
      {#if agentSummary.groups.length}
        {#each agentSummary.groups as g (g.agent)}
          <details class="agent-row">
            <summary><span class="dot agent" aria-hidden="true"></span> <span class="agent-name">{g.agent}</span>{#if g.count > 1}<span class="muted"> ×{g.count}</span>{/if}</summary>
            <p class="agent-task muted">{g.task}</p>
          </details>
        {/each}
      {:else}
        <p class="muted small">{sessions.isResearch ? 'No delegations yet in this session.' : 'Delegation is a research-session capability.'}</p>
      {/if}
    </section>
  </div>
  {/if}
  <footer>Local by design. Yours to control.</footer>
</aside>

<style>
  .context { height: 100%; display: flex; flex-direction: column; border-left: 1px solid var(--ds-color-border); background: var(--ds-color-background); }
  .tabs { display: flex; gap: var(--ds-space-1); }
  .tabs [role="tab"] { display: inline-flex; align-items: center; gap: .3rem; padding: var(--ds-space-2); font-size: var(--ds-font-nav); min-height: 32px; color: var(--ds-color-muted); border-radius: 6px; }
  /* Selected tab: styled from aria-selected (visual and accessible state
     can't disagree) with a pseudo-element underline — a shape, not colour
     alone; never box-shadow, which forced-colors mode removes. */
  .tabs [role="tab"] { position: relative; }
  .tabs [role="tab"][aria-selected="true"] { color: var(--ds-color-text); background: var(--ds-color-hover); }
  .tabs [role="tab"][aria-selected="true"]::after { content: ''; position: absolute; inset: auto 6px 0; border-block-end: 2px solid var(--ds-color-accent); border-radius: 2px; }
  .tabs [role="tab"]:focus-visible { outline-offset: -2px; }
  /* A running session: a STATIC marker (WCAG 2.2.2); completion is announced by the live regions. */
  .live-dot { width: 7px; height: 7px; border-radius: 50%; background: var(--ds-color-success); flex-shrink: 0; }
  .context-body.work { padding: var(--ds-space-3); gap: var(--ds-space-4); }
  /* Every turn is a native <details>: summary is one line, the body holds
     analysis + steps + delegations, so the past collapses as a unit. */
  .work-turn { display: block; border-top: 1px solid var(--ds-color-border); }
  .work-turn > summary { display: flex; align-items: center; gap: .45rem; padding: .45rem .2rem; cursor: pointer; list-style: none; font-size: .78rem; min-width: 0; }
  .work-turn > summary::-webkit-details-marker { display: none; }
  .work-turn > summary::before { content: '▸'; color: var(--ds-color-muted); flex-shrink: 0; }
  .work-turn[open] > summary::before { content: '▾'; }
  .work-turn > summary:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: -2px; border-radius: 6px; }
  .turn-body { display: grid; gap: .35rem; padding: .1rem 0 .5rem .9rem; }
  .analysis { display: grid; gap: .15rem; }
  .delegations { display: grid; }
  /* Session tab: ward link, deliverables, grouped agents. */
  .ward-link { color: var(--ds-color-text); text-decoration: underline; text-decoration-color: var(--ds-color-border-strong); text-underline-offset: 2px; }
  .ward-link:hover { text-decoration-color: var(--ds-color-accent); }
  .deliverables { margin-top: var(--ds-space-2); border-top: 1px solid var(--ds-color-border); padding-top: var(--ds-space-2); display: grid; gap: .2rem; }
  .del-title { margin: 0 0 .1rem; font-size: .68rem; text-transform: uppercase; letter-spacing: .06em; }
  .del-note { text-transform: none; letter-spacing: 0; font-size: .68rem; }
  .del-file { margin: 0; font-size: .74rem; display: flex; align-items: center; gap: .35rem; min-width: 0; overflow-wrap: anywhere; }
  .del-file.missing { color: var(--ds-color-danger-text); text-decoration: line-through; }
  .agent-row summary { display: flex; align-items: center; gap: .4rem; padding: .25rem .1rem; cursor: pointer; list-style: none; font-size: .78rem; }
  .agent-row summary::-webkit-details-marker { display: none; }
  .agent-row .agent-name { color: var(--ds-color-text); font-weight: 600; }
  .agent-task { margin: 0 0 .3rem 1rem; font-size: .72rem; }
  /* "Now" card: the session's last outcome when idle — what happened and
     the way forward, instead of an empty panel. */
  .now-card { margin: 0 0 .6rem; padding: .55rem .7rem; border: 1px solid var(--ds-color-border); border-radius: 8px; background: var(--ds-color-surface); display: grid; gap: .25rem; }
  .now-head { display: flex; align-items: baseline; gap: .4rem; font-size: .8rem; margin: 0; }
  .now-dot { width: .5rem; height: .5rem; border-radius: 50%; display: inline-block; }
  .now-dot.done { background: var(--ds-color-success); }
  .now-fig { margin: 0; font-size: .74rem; color: var(--ds-color-muted); font-variant-numeric: tabular-nums; }
  .now-hint { margin: 0; font-size: .72rem; }
  /* Earlier turns collapse to one line; the native summary keeps them
     findable and keyboard-operable, and the exclusive group keeps the
     panel short. */
  .turn-gist { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ds-color-text); }
  .turn-meta { flex-shrink: 0; font-size: .68rem; }
  .delegation-card { display: grid; grid-template-columns: max-content minmax(0, 1fr) max-content; gap: .15rem .6rem; align-items: baseline; padding: .4rem .6rem; margin: .2rem 0; border: 1px solid color-mix(in oklab, var(--ds-color-accent) 45%, transparent); border-radius: 8px; background: var(--ds-color-surface); font-size: .78rem; min-width: 0; container-type: inline-size; }
  .delegation-card .del-agent { font-weight: 600; }
  .delegation-card .del-task { color: var(--ds-color-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
  .delegation-card .del-cost { color: var(--ds-color-muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
  @container (max-width: 30rem) {
    .delegation-card { grid-template-columns: minmax(0, 1fr) max-content; }
    .delegation-card .del-task { grid-column: 1 / -1; grid-row: 2; white-space: normal; overflow-wrap: anywhere; }
    .delegation-card .del-cost { white-space: normal; text-align: right; }
    .delegation-card .del-tools { grid-row: 3; }
  }
  .delegation-card.failed .del-cost { color: var(--ds-color-danger-text); }
  .delegation-card .pulse { display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: var(--ds-color-success); margin-right: .3rem; }
  .delegation-card .del-tools { grid-column: 1 / -1; color: var(--ds-color-muted); font-size: .7rem; }
  .context-body:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: -2px; }
  .run-foot { margin-top: .6rem; padding-top: .5rem; border-top: 1px solid var(--ds-color-border); color: var(--ds-color-muted); font-size: .74rem; font-variant-numeric: tabular-nums; }
  .run-breakdown { margin-top: .3rem; }
  .run-breakdown summary { cursor: pointer; }
  .run-breakdown ul { margin: .3rem 0 0; padding-left: 1.1rem; display: grid; gap: .1rem; }
  .run-breakdown .be-role { display: inline-block; min-width: 4.2rem; text-transform: capitalize; }

  .ward-line { display: flex; align-items: center; gap: .35rem; margin: 0; font-size: .76rem; color: var(--ds-color-success-text); }
  .header-actions { display: inline-flex; align-items: center; gap: var(--ds-space-1); }
  .context-body { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; padding: var(--ds-space-4); display: flex; flex-direction: column; gap: var(--ds-space-6); color: var(--ds-color-muted); font-size: var(--ds-font-control); line-height: 1.7; }
  .ctx-section { display: grid; gap: var(--ds-space-2); align-content: start; }
  .ctx-title { display: flex; align-items: center; gap: var(--ds-space-2); margin: 0; font-size: 0.66rem; text-transform: uppercase; letter-spacing: 0.07em; color: var(--ds-color-muted); }
  .ward-card { border: 1px solid color-mix(in oklch, var(--ds-color-success) 25%, transparent); border-radius: 10px; padding: var(--ds-space-3); background: var(--ds-color-surface); display: grid; gap: var(--ds-space-2); }
  .ward-card .name { margin: 0; font-weight: 600; color: var(--ds-color-success-text); }
  .ward-card .type { margin: 0; font-size: 0.72rem; color: var(--ds-color-muted); }
  .ward-card .desc { margin: 0; font-size: 0.76rem; color: var(--ds-color-text); }
  .ctx-row { display: flex; align-items: center; gap: var(--ds-space-2); margin: 0; padding: var(--ds-space-1) var(--ds-space-2); border: 1px solid var(--ds-color-border); border-radius: 6px; background: var(--ds-color-surface); font-size: 0.78rem; }
  .dot { width: 6px; height: 6px; border-radius: 50%; flex-shrink: 0; }
  .dot.agent { background: var(--ds-color-success); }
  .muted { color: var(--ds-color-muted); }
  .small { font-size: 0.75rem; margin: 0; }
  footer { padding: var(--ds-space-4); font-size: 0.6875rem; color: var(--ds-color-muted); }
  .sr-only { position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; border: 0; }
</style>
