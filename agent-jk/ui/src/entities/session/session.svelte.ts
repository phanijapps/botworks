// The conversation roster and the active session’s transcript.
import {
  createSession,
  getDefaultModel,
  getSessionState, lookupSessionState,
  listSessions,
  syncChatMessages,
  type ChatMessage,
  type SessionExecution,
  type SessionStateResponse,
  type SessionView,
} from '../../shared/api/client';
import { createTimeline, type Timeline, type GoalPlan } from '../../shared/sse/timeline.svelte';
import { parseStamp, stampBefore, type Stamp } from '../../shared/sse/stamps';

export type SessionGroups = {
  chat: SessionView | null;
  unassigned: SessionView[];
  byAgent: Map<string, SessionView[]>;
};

export function createSessions() {
  let sessions = $state<SessionView[]>([]);
  let activeId = $state('default');
  let transcripts = $state<Record<string, ChatMessage[]>>({});
  let cursors = $state<Record<string, number>>({});
  let model = $state(''); // catalog-backed picker sets this
  let loading = $state(true);
  let rosterError = $state('');
  let originalResearchIntent = $state<import('../../shared/api/schema').components['schemas']['OriginalResearchIntent'] | undefined>();
  // The session's execution rows (root, analyst, children) with their
  // cost — the Work tab's run footer (run-legibility).
  let executions = $state<SessionExecution[]>([]);
  let chatUsage = $state<SessionStateResponse["chat_usage"]>();
  let snapshotPlan = $state<GoalPlan | undefined>();
  let snapshotProgress = $state<import('../../shared/sse/timeline.svelte').GoalProgress | undefined>();
  // Guards the executions/cost read: only the NEWEST state response may
  // write them.
  let stateGeneration = 0;
  let purposeGeneration = 0;
  let sendError = $state('');

  const groups = $derived.by<SessionGroups>(() => {
    const g: SessionGroups = { chat: null, unassigned: [], byAgent: new Map() };
    for (const s of sessions) {
      if (s.id === 'default') g.chat = s; // the ONE quick chat
      else if (s.type === 'research') {
        if (s.agent) g.byAgent.set(s.agent, [...(g.byAgent.get(s.agent) ?? []), s]);
        else g.unassigned.push(s);
      }
      // Legacy chat-typed engine sessions (pre-migration goal runs)
      // stay out of the navigator until run-state surfacing lands.
    }
    return g;
  });
  const active = $derived.by<SessionView | null>(
    () => sessions.find((s) => s.id === activeId) ?? null,
  );
  const isResearch = $derived.by(() => active?.type === 'research');
  // The active session's Timeline stream — ONE EventSource per active
  // conversation, owned above the views. Log, narration and the context
  // window share it. The stream drops on session switch and unmount.
  const timeline: Timeline = createTimeline();
  let defaultStreamReady = $state(false);
  $effect(() => {
    const id = activeId;
    // The default session is created by the first successful transcript read.
    if (id === 'default' && !defaultStreamReady) return;
    timeline.connect(id);
    return () => timeline.close();
  });
  // The run a view started in the active session (the anchor for
  // "live" reads of the timeline); null after a switch.
  let run: { session: string; at: Stamp } | null = null;
  /** Bumped when live rows are appended to the active transcript (so
   *  derived views re-run without replacing the array identity twice). */
  let transcriptEpoch = $state(0);
  // Live transcript: the steps panel is built from transcript ROWS, and the
  // rows are written to the store as the run progresses — but the store
  // only loaded them once at session open, so a running subagent never
  // appeared until a page refresh. Pull them incrementally, driven by the
  // frames the SSE stream already delivers (no polling): on a frame that
  // produces rows, fetch everything after the saved cursor and append.
  // Bursts coalesce: a fast tool loop emits many frames per second, and
  // one fetch per quiet moment is enough.
  let refreshTimer: ReturnType<typeof setTimeout> | null = null;
  let refreshPending = false;
  // If the bounded reads finish during generation, later durable frames
  // wake recovery. Keep one cursor per interrupted session, without polling.
  const interrupted = new Map<string, number>();
  // The daemon's contract: a sync answers rows strictly after the cursor
  // it was asked for. A replay, a proxy or a mock may re-send what we
  // already hold; a re-sent row must not land twice — a duplicated user
  // row doubles its turn and the transcript's keyed each collides (17; a
  // row without a seq is kept, never guessed away).
  function afterCursor(rows: ChatMessage[], cursor: number): ChatMessage[] {
    return rows.filter((m) => (m.seq ?? Number.MAX_SAFE_INTEGER) > cursor);
  }
  // A timeline refresh and a send can read the same page concurrently.
  // Compare with the cursor at commit time, after the network wait.
  async function syncTranscript(id: string, activeOnly = false) {
    const deletion = deletedAt.get(id);
    for (;;) {
      const asked = cursors[id] ?? 0;
      const page = await syncChatMessages(asked, 200, id);
      if (deletedAt.get(id) !== deletion || (activeOnly && id !== activeId)) return false;
      const current = cursors[id] ?? 0;
      const fresh = afterCursor(page.messages, current);
      const cursor = fresh.reduce((max, row) => Math.max(max, row.seq ?? 0), Math.max(current, page.nextCursor));
      if (fresh.length) {
        transcripts = { ...transcripts, [id]: [...(transcripts[id] ?? []), ...fresh] };
        transcriptEpoch++;
      }
      const after = interrupted.get(id);
      if (after !== undefined && transcripts[id]?.some(row => row.seq > after && row.role === 'assistant' && !row.tool_calls)) {
        interrupted.delete(id);
      }
      cursors = { ...cursors, [id]: cursor };
      if (!page.truncated) return true;
      if (cursor <= asked) throw new Error('Transcript pagination stalled');
    }
  }

  async function refreshTranscript() {
    refreshPending = false;
    if (cursors[activeId] === undefined) return;
    try {
      const id = activeId;
      const recovering = interrupted.has(id);
      if (await syncTranscript(id, true) && recovering && id === activeId) void loadState(id);
    } catch {
      /* transient: the next frame retries */
    }
  }
  function scheduleTranscriptRefresh(delay = 120) {
    refreshPending = true;
    if (refreshTimer !== null) return;
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      if (refreshPending) void refreshTranscript();
    }, delay);
  }
  // A run's LAST row (the answer) is committed within ~2ms of its terminal
  // `session` frame — but the step frame 1ms before it already armed the
  // 120ms coalescer, so the terminal's own refresh was absorbed and the
  // pull ran before the row existed. Nothing follows a terminal, so the
  // answer stayed missing until the next unrelated sync (measured: 2.7s
  // with the roster already saying "completed"). One delayed re-pull
  // closes it; the daemon's ordering makes 400ms comfortably safe.
  function scheduleTerminalRefresh() {
    setTimeout(() => { refreshPending = true; void refreshTranscript(); }, 400);
  }
  $effect(() => () => {
    purposeGeneration++;
  });
  // A Quick Chat agent command has a durable user row even while the POST
  // is in flight. Read it once per preview goal, using the usual cursor guard.
  const previewGoal = $derived(timeline.answer?.goal_message_id);
  $effect(() => {
    if (previewGoal && !isResearch) scheduleTranscriptRefresh(0);
  });
  $effect(() => timeline.onFrame((ev) => {
    if (!isResearch) {
      if (interrupted.has(activeId) && (ev.kind === 'session' || ev.kind === 'tool_call')) {
        scheduleTranscriptRefresh();
      }
      return;
    }
    // Frames that write transcript rows: a tool result, a model step, a
    // delegation edge, a terminal. (chat_delta is volatile; the row lands
    // with the step frame.)
    if (ev.kind === 'tool_call' || ev.kind === 'surface_published' || ev.kind === 'agent_step' || ev.kind === 'delegation_completed' || ev.kind === 'session') {
      if (ev.executionId === undefined || ev.executionId.startsWith('exec-')) {
        scheduleTranscriptRefresh();
        if (ev.kind === 'session' && /completed|failed|cancelled/i.test(ev.text ?? '')) scheduleTerminalRefresh();
      }
    }
    // The sidebar's "working" badge reads the roster's run flag: set when
    // a run starts, cleared when it ends — and the end is this terminal
    // frame. Without re-reading the roster here, a run started from
    // another tab or the API left the badge stuck on "working" until a
    // manual reload (2026-12-01).
    if (ev.kind === 'session' && /completed|failed|cancelled|partial/i.test(ev.text ?? '')) {
      void loadRoster();
      if (!ev.replayed) void loadState(activeId);
    }
    if (ev.kind === 'agent_step' && run !== null && !stateRefreshedForRun) {
      // a replayed step of a PREVIOUS turn (stamped before this run began)
      // is not the run's first step; a frame without a stamp counts as the run's
      const at = ev.timestamp ? parseStamp(ev.timestamp) : null;
      if (at === null || !stampBefore(at, run.at)) {
        stateRefreshedForRun = true;
        void loadState(activeId);
      }
    }
  }));
  /** A send started in the ACTIVE session: terminal frames stamped before
   *  this moment (or from another session) are previous runs' decisions. */
  function beginRun() {
    run = { session: activeId, at: { ms: Date.now(), ns: 0 } };
    stateRefreshedForRun = false; // the run's first live step re-reads the state
  }
  // A run claims the session's purpose and opens its execution rows as
  // it starts: the first step frame a run's stream delivers (replayed
  // or live — a reconnect re-delivers the run's own steps) re-reads the
  // state once, so the run details (the original purpose, the plan) are
  // there mid-run.
  let stateRefreshedForRun = true;

  let deletionEpoch = 0;
  const deletedAt = new Map<string, number>();
  let rosterGeneration = 0;

  async function loadRoster() {
    const generation = ++rosterGeneration;
    const epoch = deletionEpoch;
    let all: SessionView[] | null = null;
    // Page the roster until complete (bounded: 5 pages x 100 — beyond
    // that the cap holds and a "show all" control lands later). The
    // cursor is the server's `next_cursor`, passed through — never
    // constructed here (contract-parity); a truncated page without one
    // ends the loop.
    let cursor: string | undefined;
    let incomplete = false;
    for (let page = 0; page < 5; page++) {
      const res = await listSessions(100, cursor);
      if (!res.ok) { incomplete = true; break; }
      all = page === 0 ? res.sessions : [...(all ?? []), ...res.sessions];
      incomplete = res.truncated;
      if (!res.truncated || !res.nextCursor) break;
      cursor = res.nextCursor;
    }
    if (generation !== rosterGeneration || epoch !== deletionEpoch) return;
    if (all !== null) {
      const active = sessions.find((s) => s.id === activeId);
      if (active && (incomplete || active.agent) && !all.some((s) => s.id === active.id)) all.push(active);
      sessions = all;
      rosterError = '';
    } else {
      rosterError = 'daemon';
    }
    // The quick chat is ALWAYS there — locally injected when the daemon
    // omits it or the roster call fails (it is created on first send).
    if (!sessions.some((s) => s.id === 'default')) {
      sessions = [
        {
          id: 'default',
          type: 'chat',
          status: 'created',
          is_warden: false,
          updated_at: new Date().toISOString(),
        },
        ...sessions,
      ];
    }
  }

  async function loadTranscript(sessionId: string) {
    const deletion = deletedAt.get(sessionId);
    // FULL reload from seq 0: mounting replaces the cache with the
    // complete history (an incremental read from the saved cursor
    // would blank a remounted Chat when no new rows exist).
    let cursor = 0;
    const rows: ChatMessage[] = [];
    for (;;) {
      const asked = cursor;
      const page = await syncChatMessages(asked, 200, sessionId);
      rows.push(...afterCursor(page.messages, asked));
      cursor = page.messages.reduce((max, row) => Math.max(max, row.seq ?? 0), page.nextCursor);
      if (!page.truncated) break;
      if (cursor <= asked) throw new Error('Transcript pagination stalled');
    }
    if (deletedAt.get(sessionId) !== deletion) return;
    if (sessionId !== 'default' && !sessions.some((s) => s.id === sessionId)) return;
    if (cursor >= (cursors[sessionId] ?? 0)) {
      cursors = { ...cursors, [sessionId]: cursor };
      transcripts = { ...transcripts, [sessionId]: rows };
    }
    if (sessionId === 'default') defaultStreamReady = true;
  }

  /** Initial load: roster + the active session's transcript. */
  async function load() {
    loading = true;
    sendError = '';
    try {
      try {
        const model0 = await getDefaultModel();
        if (model0 && model === '') model = model0;
      } catch {
        /* non-critical */
      }
      await loadRoster();
      await loadTranscript(activeId);
      await loadState(activeId);
    } catch {
      sendError = 'daemon';
    } finally {
      loading = false;
    }
  }

  /** Load the active session's state: the original research purpose, the
   *  execution rows, the goal plan and progress. */
  async function loadState(sessionId: string) {
    const mineState = ++stateGeneration;
    const minePurpose = ++purposeGeneration;
    const state = await getSessionState(sessionId);
    if (sessionId !== activeId) return; // switched away
    if (mineState !== stateGeneration) return; // a newer state response won (no stale totals)
    if (state === null) return; // a FAILED request is not a snapshot: keep what is known
    // The original purpose is part of the state snapshot.
    if (minePurpose === purposeGeneration) originalResearchIntent = state.original_research_intent;
    executions = state.executions ?? [];
    chatUsage = state.chat_usage;
    snapshotPlan = state.goal_plan;
    snapshotProgress = state.goal_progress;
  }

  /** Switch the active session (loads its transcript on first visit). */
  async function select(sessionId: string) {
    if (sessionId === activeId) return;
    activeId = sessionId;
    sendError = '';
    originalResearchIntent = undefined;
    run = null;
    stateRefreshedForRun = true; // the previous session's run is not this one's
    executions = [];
    chatUsage = undefined;
    snapshotPlan = undefined;
		snapshotProgress = undefined;
    purposeGeneration++;
    if (interrupted.has(sessionId)) {
      await reconcile(sessionId);
      return;
    }
    if (!(sessionId in transcripts)) {
      try {
        await loadTranscript(sessionId);
      } catch {
        if (sessionId === activeId) sendError = 'daemon';
      }
    }
    if (sessionId === activeId) void loadState(sessionId);
  }

  /** Resolve an older session that is outside the bounded sidebar roster. */
  async function findResearch(id: string, isCurrent: () => boolean, recheck = false) {
    if (!recheck && sessions.some((s) => s.id === id && s.type === 'research')) return 'found';
    const result = await lookupSessionState(id);
    if (!isCurrent()) return 'cancelled';
    if (result.status !== 'found') return result.status;
    if (result.state.session.type !== 'research') return 'missing';
    sessions = sessions.some((session) => session.id === id)
      ? sessions.map((session) => session.id === id ? result.state.session : session)
      : [...sessions, result.state.session];
    return 'found';
  }

  async function newChat(agent?: string, ward?: string) {
    const res = await createSession(undefined, agent, ward);
    if (res.ok) {
      await loadRoster();
      if (!sessions.some((session) => session.id === res.session.id)) sessions = [res.session, ...sessions];
    }
    return res;
  }

  /** A disconnected exchange can still be running. Only retry reads.
   * An answer after the old cursor ends the short recovery window,
   * without attributing it to a particular submission. */
  async function reconcile(sessionId = activeId, interruptedAfter?: number, endCursor = 0) {
    const deletion = deletedAt.get(sessionId);
    if (deletion !== undefined && !sessions.some((s) => s.id === sessionId)) return false;
    if (interruptedAfter !== undefined) {
      interrupted.set(sessionId, interruptedAfter);
      if (sessionId === activeId && !timeline.connected) timeline.connect(sessionId);
    }
    let synced = false;
    for (const delay of [0, 100, 250, 500]) {
      if (delay) await new Promise(resolve => setTimeout(resolve, delay));
      if (deletedAt.get(sessionId) !== deletion) return false;
      try {
        if (!await syncTranscript(sessionId)) return false;
        synced = (cursors[sessionId] ?? 0) >= endCursor;
        if (synced && (interruptedAfter === undefined || !interrupted.has(sessionId))) break;
      } catch {
        synced = false;
      }
    }
    if (deletedAt.get(sessionId) !== deletion) return false;
    if (synced && sessionId === 'default') defaultStreamReady = true;
    await loadRoster();
    if (sessionId === activeId) await loadState(sessionId);
    return synced;
  }

  /** Clear the ACTIVE session's transcript locally after a daemon clear. */
  function clearedLocally(sessionId: string) {
    interrupted.delete(sessionId);
    deletedAt.set(sessionId, ++deletionEpoch);
    transcripts = { ...transcripts, [sessionId]: [] };
    cursors = { ...cursors, [sessionId]: 0 };
    if (sessionId === activeId) {
      // Ignore a state request started before the clear completed.
      stateGeneration++;
      purposeGeneration++;
      originalResearchIntent = undefined;
      executions = [];
      chatUsage = undefined;
      if (!isResearch) void loadState(sessionId);
      snapshotPlan = undefined;
      snapshotProgress = undefined;
      if (sessionId !== 'default' || defaultStreamReady) timeline.connect(sessionId);
    }
  }

  async function deletedLocally(sessionId: string) {
    interrupted.delete(sessionId);
    deletedAt.set(sessionId, ++deletionEpoch);
    sessions = sessions.filter((s) => s.id !== sessionId);
    delete transcripts[sessionId];
    delete cursors[sessionId];
    if (activeId === sessionId) await select('default');
  }

  return {
    load,
    loadRoster,
    select,
    findResearch,
    newChat,
    reconcile,
    recovering: (id: string) => interrupted.has(id),
    clearedLocally,
    deletedLocally,
    get groups() { return groups; },
    get sessions() { return sessions; },
    /** Whether a session id is in the client's roster — the Memory view
     *  offers "Open session" only then (memory-browse D-MB7). */
    knows(id: string) {
      return sessions.some((s) => s.id === id);
    },
    get activeId() { return activeId; },
    get active() { return active; },
    get isResearch() { return isResearch; },
    get messages() { return transcripts[activeId] ?? []; },
    get cursor() { return cursors[activeId] ?? 0; },
    get model() { return model; },
    set model(value: string) { model = value; },
    get loading() { return loading; },
    get rosterError() { return rosterError; },
    get originalResearchIntent() { return originalResearchIntent; },
    get executions() { return executions; },
    get chatUsage() { return chatUsage; },
    get goalPlan() { return timeline.goalPlan ?? snapshotPlan; },
    get goalProgress() { return timeline.goalProgress ?? snapshotProgress; },
    get timeline() { return timeline; },
    beginRun,
    /** When the run of the ACTIVE session began (epoch ms), or null: the
     *  anchor for "live" reads of the timeline — only frames received at
     *  or after it belong to this run (the previous run's narration must
     *  never pass for the new one's). */
    get runSince() { return run && run.session === activeId ? run.at.ms : null; },
    get transcriptEpoch() { return transcriptEpoch; },
    isRunning(id: string) {
      return sessions.some((s) => s.id === id && s.run === 'running');
    },
    get sendError() { return sendError; },
    set sendError(value: string) { sendError = value; },
  };
}

export type Sessions = ReturnType<typeof createSessions>;
