<script lang="ts">
  import { tick } from 'svelte';
  import OutputsPanel from './OutputsPanel.svelte';
  import { X, Users, ListTree, FolderOpen } from '@lucide/svelte';
  import type { Sessions } from '../entities/session/session.svelte';
  import { conversationTurns, type ConversationTurn } from '../features/chat-stream/conversation-turns';
  import WorkSteps from '../features/chat-stream/WorkSteps.svelte';
  import DelegationHandoff from '../features/chat-stream/DelegationHandoff.svelte';
  import { parseCalls, taskGist } from '../features/chat-stream/steps';
  import { isDelegationLaunch, delegationTarget, normalizeDelegation } from '../features/chat-stream/delegation';
  import { deriveContextUsage } from '../features/chat-stream/context-meter';
  import { deriveLive } from '../features/chat-stream/live-activity';
  import LiveNarration from '../features/chat-stream/LiveNarration.svelte';
  import type { DelegationPayload, MemoryRecallContext, Timeline } from '../shared/sse/timeline.svelte';
  import type { components } from '../shared/api/schema';
  import { fmtTokens } from '../shared/ui/format';
  import { fmtDuration } from '../entities/timeline-event/duration';
  import { PANEL_TABS, type PanelTab } from './layout-rules';
  import type { Layout } from './layout.svelte';

  // FSD note: the app layer composes features — importing the step view
  // here is app → features (allowed), not a cross-feature import.
  let { sessions, layout, inDrawer = false, workRequest, onclose, onmessage }: {
    sessions: Sessions; layout: Layout;
    inDrawer?: boolean; workRequest?: { key: string; trigger: HTMLButtonElement }; onclose: () => void; onmessage: (id: string) => void;
  } = $props();

  // Outputs is the default. Log keeps the existing persisted work key and
  // transient jump-to-turn behavior.
  let overriddenRequest = $state<typeof workRequest>();
  const tab = $derived<PanelTab>(workRequest && workRequest !== overriddenRequest ? 'work' : layout.tabFor(sessions.isResearch));
  let workBody = $state<HTMLDivElement>();
  $effect(() => {
    const request = workRequest;
    const body = workBody;
    if (!request || !body) return;
    void tick().then(() => {
      if (workRequest !== request || workBody !== body) return;
      const turn = Array.from(body.querySelectorAll<HTMLDetailsElement>('details[data-work-key]')).find((item) => item.dataset.workKey === request.key);
      if (turn) {
        turn.open = true;
        body.scrollTop += turn.getBoundingClientRect().top - body.getBoundingClientRect().top;
        turn.querySelector('summary')?.focus({ preventScroll: true });
      } else body.focus({ preventScroll: true });
    });
  });
  function selectTab(next: PanelTab) {
    overriddenRequest = workRequest;
    layout.setRightTab(next);
  }
  const tabEls = $state<Partial<Record<PanelTab, HTMLButtonElement>>>({});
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
  const live = $derived<Timeline>(sessions.timeline);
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
      // A card the stream left `running` (a restart closed the child as
      // interrupted without a completion frame, 40): the state surface ends it.
      const seen = byExec.get(e.id);
      if (seen && seen.status === 'running' && e.status !== 'running') byExec.set(e.id, { ...seen, status: e.status });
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
  function tokenTotals(input: number, output: number) {
    return [input ? `${fmtTokens(input)} prompt tokens` : '', output ? `${fmtTokens(output)} completion tokens` : ''].filter(Boolean).join(' · ');
  }

  function executionTokens(input: number, output: number) {
    if (input && output) return `${fmtTokens(input)} → ${fmtTokens(output)}`;
    if (input) return `${fmtTokens(input)} in`;
    return output ? `${fmtTokens(output)} out` : '';
  }

  const runCost = $derived.by(() => {
    const ex = sessions.executions;
    const sum = (k: 'tokens_in' | 'tokens_out') => ex.reduce((n, e) => n + (e[k] ?? 0), 0);
    const started = ex.length ? Math.min(...ex.map((e) => Date.parse(e.started_at))) : NaN;
    const finished = ex.filter((e) => e.finished_at).map((e) => Date.parse(e.finished_at ?? ''));
    const elapsed = Number.isNaN(started) || !finished.length ? 0 : Math.max(...finished) - started;
    return { tokensIn: sum('tokens_in'), tokensOut: sum('tokens_out'), delegations: ex.filter((e) => e.role === 'delegated').length, elapsedMs: elapsed, count: ex.length };
  });
  type DelegationCard = { execId: string; agent: string; task: string; status: string; tokensIn: number; tokensOut: number; durationMs: number; handoff?: DelegationPayload['handoff']; at: number };
  // The live turn's latest intent row (auto-opens in the step view).
  // Context usage per execution (root + children), folded from the live
  // timeline's engine lines; recomputed only when the events array changes.
  const contextUsage = $derived(deriveContextUsage(live.events));
  // The live rail: the model's narration and tool calls from FRAMES (ahead
  // of the transcript refresh), for whichever execution is live now.
  const liveActivity = $derived(deriveLive(sessions.isResearch ? live.events : []));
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
          if (!fn) continue;
          try {
            const args = JSON.parse(fn.arguments ?? '{}') as { agent?: string; task?: string };
            // einohand's is a bash call whose command is `karta delegate run …` (40)
            const named = normalizeDelegation({ name: fn.name ?? '', args });
            if (!isDelegationLaunch(named.name)) continue;
            const agent = delegationTarget(named.name, named.args);
            const task = String(named.args.task ?? '');
            if (agent) out.push({ agent, task, gist: taskGist(task, 110) });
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
  type WorkTurn = ConversationTurn & { liveTurnId?: string };
  const workTurns = $derived.by<WorkTurn[]>(() => {
    const out: WorkTurn[] = conversationTurns(sessions.messages, sessions.executions, sessions.activeId, sessions.active?.agent);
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

  // Delegations belong to the TURN they happened in: the latest turn whose
  // user row precedes them in time. Rendered inside that turn, they
  // collapse with it instead of piling up at the bottom.
  const turnStarts = $derived(workTurns.map((t) => ({ key: t.key, at: t.user?.created_at ? Date.parse(t.user.created_at) : 0 })));
  function turnKeyFor(at: number): string | undefined {
    let best: { key: string; at: number } | undefined;
    for (const t of turnStarts) if (t.at <= at && (!best || t.at > best.at)) best = t;
    return best?.key;
  }
  const delegationsByTurn = $derived.by<Record<string, DelegationCard[]>>(() => {
    const out: Record<string, DelegationCard[]> = {};
    for (const d of delegations) { const k = turnKeyFor(d.at) ?? turnStarts[turnStarts.length - 1]?.key; if (k) (out[k] ??= []).push(d); }
    return out;
  });

  function recallText(recall: MemoryRecallContext) {
    switch (recall.status) {
      case 'added':
        return `Automatic Alaya recall added ${recall.memory_count} memory and ${recall.knowledge_count} knowledge records to this prompt.`;
      case 'empty': return 'Automatic Alaya recall added no records to this prompt.';
      case 'disabled': return 'Automatic Alaya recall is disabled for this agent.';
      case 'unavailable': return 'Automatic Alaya recall is unavailable.';
      case 'omitted': return 'This prompt has no automatic Alaya context section.';
      case 'failed': return 'Automatic Alaya recall could not complete.';
    }
  }

  // Newest turn first: "now" leads, the past follows and collapses.
  const turnsNewestFirst = $derived([...workTurns].reverse());
  const inspectingEarlierTurn = $derived(!!workRequest && workRequest.key !== turnsNewestFirst[0]?.key);
  // A turn's step count for its collapsed summary (from its rows).
  function turnStepCount(rows: import('../shared/api/client').ChatMessage[]): number {
    let n = 0;
    for (const m of rows) if (m.role === 'assistant' && m.tool_calls) n += parseCalls(m).length;
    return n;
  }
  function tokenCount(counter: components['schemas']['ChatTokenCount']) {
    if (counter.status === 'unavailable' || counter.value === undefined) return 'Unavailable';
    return counter.value.toLocaleString('en-US') + (counter.status === 'partial' ? ' (partial)' : '');
  }

  // The session's last outcome, for the idle "Now" card: the most recent
  // terminal root execution + what it produced.
  const lastResult = $derived.by<null | { status: string; at: string; duration: number; tokensIn: number; tokensOut: number; delegations: number }>(() => {
    if (!sessions.isResearch) return null;
    const roots = sessions.executions.filter((e) => e.role === 'root' && e.finished_at);
    if (!roots.length) return null;
    const r = roots[roots.length - 1];
    const delegated = sessions.executions.filter((e) => e.role === 'delegated').length;
    const duration = Date.parse(r.finished_at ?? '') - Date.parse(r.started_at);
    return { status: r.status, at: r.finished_at ?? '', duration: duration > 0 ? duration : 0, tokensIn: r.tokens_in ?? 0, tokensOut: r.tokens_out ?? 0, delegations: delegated };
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
          aria-label={({ work: 'Log', context: 'Outputs', outputs: 'Outputs' })[t]}
          aria-describedby={t === 'work' && running ? 'right-tab-work-live' : undefined}
          aria-selected={tab === t}
          tabindex={tab === t ? 0 : -1}
          bind:this={tabEls[t]}
          onclick={() => selectTab(t)}
        >
          {#if t === 'work'}
            <ListTree size={13} aria-hidden="true" /> Log
            {#if running}
              <span class="live-dot" aria-hidden="true"></span>
              <!-- The live state, as a DESCRIPTION of the tab (not its
                   name): "Work, tab, working" — named state without
                   polluting the name (WCAG 2.2.2 stays: the dot is static). -->
              <span id="right-tab-work-live" class="sr-only">working</span>
            {/if}
          {:else}
            <FolderOpen size={13} aria-hidden="true" /> Outputs
          {/if}
        </button>
      {/each}
    </div>
    {#if inDrawer}
      <div class="header-actions">
        <button class="icon-button" onclick={onclose} aria-label="Close right sidebar"><X size={16} /></button>
      </div>
    {/if}
  </header>
  {#if tab === 'work'}
    <!-- The tool history: every turn's steps (friendly verbs, folded
         detail), grouped under the user message that started them. The
         expanded-step keys live in the layout store (right above this
         view), so a remount loses nothing. -->
    <div class="context-body work" id="right-panel-work" bind:this={workBody} role="tabpanel" aria-label="Log" tabindex="0">
      {#if workRequest && !workTurns.some((turn) => turn.key === workRequest.key)}<p class="muted small" role="status">Work details for this turn are unavailable.</p>{/if}
      {#if running}<LiveNarration activity={liveActivity} agentLabel={liveAgentLabel} />{/if}
      {#if !sessions.isResearch}
        {@const usage = sessions.chatUsage}
        {@const last = usage?.last_response}
        {#if last}
          <section class="now-card" aria-label="Last response">
            <p class="now-head">
              <strong>Last response</strong>
              <span class="now-duration" aria-label="Response duration" title={`${last.duration_ms} ms`}>{(last.duration_ms / 1000).toFixed(1)}s</span>
            </p>
            <p class="now-fig">Input {tokenCount(last.usage.input)} · Output {tokenCount(last.usage.output)}</p>
            <p class="now-fig">Cached {tokenCount(last.usage.cached)} · Uncached {tokenCount(last.usage.uncached)}</p>
            <p class="now-fig">{last.provider_requests} model request{last.provider_requests === 1 ? '' : 's'} · {last.tool_count} tool call{last.tool_count === 1 ? '' : 's'}</p>
          </section>
        {/if}
        {#if usage}
          <section class="now-fig" aria-label="Current conversation">
            <strong>Current conversation</strong>
            <p class="now-fig">Input {tokenCount(usage.current_conversation.input)} · Output {tokenCount(usage.current_conversation.output)}</p>
          </section>
          <section class="run-foot" aria-label="Historical usage">
            <strong>Historical usage</strong>
            <p class="now-fig">Input {tokenCount(usage.historical_usage.input)} · Output {tokenCount(usage.historical_usage.output)}</p>
          </section>
        {:else if sessions.messages.length}
          <p class="now-fig">Quick Chat usage unavailable</p>
        {/if}
      {/if}
      {#if sessions.messages.length === 0 && !running}
        {#if sessions.isResearch}<p class="muted small">No work yet — send a research question and the steps appear here as the run works.</p>{/if}
      {:else}
        <!-- IDLE: the last outcome leads, with the way forward. -->
        {#if !running && lastResult && !inspectingEarlierTurn}
          <section class="now-card" aria-label="Last result">
            <p class="now-head">
              <span class="now-dot" class:done={lastResult.status === 'completed'} class:failed={['failed', 'cancelled', 'interrupted'].includes(lastResult.status)} aria-hidden="true"></span>
              <strong>{lastResult.status}</strong>
              <time class="muted" datetime={lastResult.at}>{new Date(lastResult.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</time>
              {#if lastResult.duration}<span class="now-duration" aria-label="Session elapsed time">{fmtDuration(lastResult.duration)}</span>{/if}
            </p>
            {#if lastResult.tokensIn || lastResult.tokensOut || lastResult.delegations}
              <p class="now-fig" aria-label="Session totals">
                {tokenTotals(lastResult.tokensIn, lastResult.tokensOut)}
                {#if lastResult.delegations}{lastResult.tokensIn || lastResult.tokensOut ? ' · ' : ''}{lastResult.delegations} delegation{lastResult.delegations > 1 ? 's' : ''}{/if}
              </p>
            {/if}
          </section>
        {/if}
        {#each turnsNewestFirst as turn, i (turn.key)}
          {@const dCards = delegationsByTurn[turn.key] ?? []}
          {@const recall = live.memoryRecalls[turn.key]}
          {@const isOpen = turn.live || i === 0}
          <!-- Every turn is a native disclosure: the live / latest one open,
               earlier ones one line. Its analysis, steps and delegations
               live INSIDE it, so the past collapses as a unit. -->
          <details class="work-turn" data-work-key={turn.key} name="session-turns" open={isOpen} aria-label={turn.live ? 'Current turn' : 'Turn'}>
            <summary>
              {#if turn.live}<span class="live-dot" aria-hidden="true"></span>{/if}
              <span class="turn-gist" title={turn.user?.content ?? ''}>{(turn.user?.content ?? 'Turn').replace(/\s+/g, ' ').slice(0, 80)}</span>
              <span class="turn-meta muted">{#if turn.user?.created_at}<time datetime={turn.user.created_at}>{new Date(turn.user.created_at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</time> · {/if}{turnStepCount(turn.rows)} steps{dCards.length ? ` · ${dCards.length} delegation${dCards.length > 1 ? 's' : ''}` : ''}</span>
            </summary>
            <div class="turn-body">
              {#if turn.live}
                <p class="turn-status">Running</p>
              {:else if (i > 0 || !lastResult) && turn.answers.length}
                <p class="turn-status">Answered</p>
              {/if}
              {#if recall}<p class="muted small">{recallText(recall)}</p>{/if}
              <WorkSteps messages={turn.user ? [turn.user, ...turn.rows] : turn.rows} liveTurnId={turn.live ? (turn.liveTurnId ?? liveTurnId) : undefined} usage={contextUsage} bind:open={layout.right.expandedSteps} bind:autoOpened={layout.right.autoOpened} />
              {#if dCards.length}
                <section class="delegations" aria-label="Delegations">
                  {#each dCards as d (d.execId)}
                    <div class="delegation-card" role="group" aria-label={`Delegation ${d.agent}`} class:running={d.status === 'running'} class:failed={d.status === 'failed' || d.status === 'cancelled'}>
                      <span class="del-agent">{d.agent}</span>
                      {#if d.task}<span class="del-task" title={d.task}>{taskGist(d.task, 90)}</span>{/if}
                      <span class="del-cost">
                        {#if d.status === 'running'}<span class="pulse" aria-hidden="true"></span>{/if}
                        <span role="status" aria-live="polite">{d.status}</span>
                        {#if d.tokensIn || d.tokensOut} · {executionTokens(d.tokensIn, d.tokensOut)}{/if}
                        {#if d.durationMs} · {fmtDuration(d.durationMs)}{/if}
                      </span>
                      {#if toolMix.get(d.execId)}<span class="del-tools">{toolMix.get(d.execId)}</span>{/if}
                      {#if d.handoff}<DelegationHandoff handoff={d.handoff} />{/if}
                    </div>
                  {/each}
                </section>
              {/if}
            </div>
          </details>
        {/each}
        {#if sessions.isResearch && (runCost.count > 1 || runCost.tokensIn || runCost.tokensOut)}
          <footer class="run-foot" aria-label="Run cost">
            <!-- Totals are per SESSION: the root execution is one per session
                 and accumulates tokens across its runs. -->
            <span>Session: {[
              tokenTotals(runCost.tokensIn, runCost.tokensOut),
              runCost.delegations ? `${runCost.delegations} delegation${runCost.delegations > 1 ? 's' : ''}` : '',
              runCost.elapsedMs ? fmtDuration(runCost.elapsedMs) : '',
            ].filter(Boolean).join(' · ')}</span>
            <details class="run-breakdown">
              <summary>Per execution</summary>
              <ul>
                {#each sessions.executions as e (e.id)}
                  <li><span class="be-role">{e.role}</span> {e.agent} · {e.tokens_in || e.tokens_out ? `${executionTokens(e.tokens_in, e.tokens_out)} · ` : ''}{e.started_at && e.finished_at ? `${fmtDuration(Date.parse(e.finished_at) - Date.parse(e.started_at))} · ` : ''}{e.status}</li>
                {/each}
              </ul>
            </details>
          </footer>
        {/if}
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
  {:else}
    <OutputsPanel {sessions} {deliverables} {onmessage} />
  {/if}

</aside>

<style>
  .context { height: 100%; display: flex; flex-direction: column; border-inline-start: 1px solid var(--ds-color-workspace-outline); background: var(--ds-color-work-background); }
  .tabs { align-self: stretch; gap: 0 var(--ds-space-4); font-size: var(--ds-font-nav); }
  /* A running session: a STATIC marker (WCAG 2.2.2); completion is announced by the live regions. */
  .live-dot { width: 7px; height: 7px; border-radius: 50%; background: var(--ds-color-success); flex-shrink: 0; }
  .context-body.work { padding: var(--ds-space-3); gap: var(--ds-space-4); }
  /* Every turn is a native <details>: summary is one line, the body holds
     analysis + steps + delegations, so the past collapses as a unit. */
  .work-turn { display: block; border-top: 1px solid var(--ds-color-border); }
  .work-turn > summary { display: flex; align-items: center; gap: var(--ds-space-2); padding: var(--ds-space-2) var(--ds-space-1); cursor: pointer; list-style: none; font-size: var(--ds-font-nav); min-width: 0; }
  .work-turn > summary::-webkit-details-marker { display: none; }
  .work-turn > summary::before { content: '▸'; color: var(--ds-color-muted); flex-shrink: 0; }
  .work-turn[open] > summary::before { content: '▾'; }
  .work-turn > summary:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: -2px; border-radius: 6px; }
  .turn-body { display: grid; gap: .35rem; padding: .1rem 0 .5rem .9rem; }

  .turn-status { color: var(--ds-color-muted); font-size: var(--ds-font-caption); font-weight: var(--ds-weight-semibold); }
  .delegations { display: grid; container-type: inline-size; }
  .agent-row summary { display: flex; align-items: center; gap: .4rem; padding: .25rem .1rem; cursor: pointer; list-style: none; font-size: .78rem; }
  .agent-row summary::-webkit-details-marker { display: none; }
  .agent-row .agent-name { color: var(--ds-color-text); font-weight: 600; }
  .agent-task { margin: 0 0 .3rem 1rem; font-size: .72rem; }
  /* "Now" card: the session's last outcome when idle — what happened and
     the way forward, instead of an empty panel. */
  .now-card { margin: 0 0 .6rem; padding: .55rem .7rem; border: 1px solid var(--ds-color-workspace-outline); border-radius: 8px; background: var(--ds-color-work-surface); display: grid; gap: .25rem; }
  .now-head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ds-space-2); font-size: var(--ds-font-nav); margin: 0; }
  .now-head strong { color: var(--ds-color-text); text-transform: capitalize; }
  .now-head time { font-size: var(--ds-font-caption); }
  .now-dot { width: .5rem; height: .5rem; border-radius: 50%; display: inline-block; background: var(--ds-color-muted); }
  .now-dot.done { background: var(--ds-color-success); }
  .now-fig { margin: 0; font-size: .74rem; color: var(--ds-color-muted); font-variant-numeric: tabular-nums; }
  .now-dot.failed { background: var(--ds-color-danger-text); }
  .now-duration { margin-inline-start: auto; color: var(--ds-color-muted); font-variant-numeric: tabular-nums; }
  /* Earlier turns collapse to one line; the native summary keeps them
     findable and keyboard-operable, and the exclusive group keeps the
     panel short. */
  .work-turn[open] .turn-gist { font-weight: var(--ds-weight-semibold); }
  .turn-gist { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ds-color-text); }
  .turn-meta { max-width: 46%; text-align: end; font-size: var(--ds-font-caption); font-variant-numeric: tabular-nums; }
  .work-turn:not([open]) .turn-meta { max-width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .delegation-card { display: grid; grid-template-columns: max-content minmax(0, 1fr) max-content; gap: .15rem .6rem; align-items: baseline; padding: .4rem .6rem; margin: .2rem 0; border: 1px solid var(--ds-color-workspace-outline); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); font-size: .78rem; min-width: 0; }
  .delegation-card .del-agent { font-weight: var(--ds-weight-semibold); color: var(--ds-color-text); overflow-wrap: anywhere; }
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

  /* The header row: tabs on the left, the drawer's Close on the right. An
     explicit rule (none existed) so the two share one row in the drawer. */
  header { display: flex; align-items: center; justify-content: space-between; gap: var(--ds-space-2); min-height: 48px; flex-shrink: 0; padding: 0 var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .header-actions { display: inline-flex; align-items: center; gap: var(--ds-space-1); }
  .context-body { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; padding: var(--ds-space-4); display: flex; flex-direction: column; gap: var(--ds-space-6); color: var(--ds-color-muted); font-size: var(--ds-font-control); line-height: 1.7; }
  .ctx-section { display: grid; gap: var(--ds-space-2); align-content: start; }
  .ctx-title { display: flex; align-items: center; gap: var(--ds-space-2); margin: 0; font-size: 0.66rem; text-transform: uppercase; letter-spacing: 0.07em; color: var(--ds-color-muted); }

  .dot { width: 6px; height: 6px; border-radius: 50%; flex-shrink: 0; }
  .dot.agent { background: var(--ds-color-success); }
  .muted { color: var(--ds-color-muted); }
  .small { font-size: 0.75rem; margin: 0; }
  footer { padding: var(--ds-space-4); font-size: 0.6875rem; color: var(--ds-color-muted); }
  .context header .tabs{flex:1;width:100%;height:48px;display:flex;padding:0 12px;gap:0;border-bottom:1px solid var(--ds-color-border)}
  .tabs button[role="tab"]{flex:1;min-width:0;width:50%;justify-content:center;padding:0;font-size:calc(12px * var(--ds-type-scale))}
  .tabs button :global(svg){display:none}
  .context{border-color:var(--ds-color-border)}
  @media(max-width:800px), (max-width:1000px) and (max-height:500px) {
    header { min-height:56px; }
    .context header .tabs { height:54px;min-width:0;padding-inline:0; }
    .context header .tabs button { min-height:44px; }
    .header-actions .icon-button { width:44px;height:44px; }
  }
</style>
