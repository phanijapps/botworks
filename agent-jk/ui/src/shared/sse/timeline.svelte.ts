// The centralized SSE Timeline Tree store (runes-based, per the
// frontend constitution): one EventSource per active session over
// GET /api/sessions/{id}/events — durable replay first, then the live
// tail. The SESSION ENTITY owns the one stream per active session
// (workspace-panels G1 F4): Chat and the right panel are views over it,
// so closing the panel changes nothing about the connection. Every event
// carries a stable id (reconnect replay dedupes).
import type { components } from "../api/schema";
import { applyContextEvent, parseContextLine, type ContextUsage } from "./context-meter";
import { RecentIds } from "./recent-ids";
import { parseStamp, stampBefore, type Stamp } from "./stamps";
import { applySteering, type SteeringEvent, type SteeringRecord } from './steering-status';

/** The contract's TimelineEventKind (regenerated) — the closed set the
 * daemon streams; re-exported for consumers that want it. */
export type TimelineEventKind = components["schemas"]["TimelineEventKind"];
/** The contract's ward transition payload (ward_entered/ward_created). */
export type WardEventPayload = components["schemas"]["WardEventPayload"];
/** The contract's delegation lifecycle payload (delegation_started/completed). */
export type DelegationPayload = components["schemas"]["DelegationPayload"];
export type ExecutionTelemetry = components["schemas"]["ExecutionTelemetry"];
export type GoalPlan = components["schemas"]["GoalPlan"];
export type GoalPlanEvent = components["schemas"]["GoalPlanEvent"];
export type GoalProgress = components["schemas"]["GoalProgress"];
export type MemoryRecallContext = components["schemas"]["MemoryRecallContext"];

export type TimelineEvent = {
  artifact?: components["schemas"]["ArtifactReceipt"];
  compaction?: components["schemas"]["CompactionStats"];
  id: string;
  kind: TimelineEventKind | string;
  text: string;
  /** The acting agent ("root" or a sub-agent's name) and
   *  its execution — every frame, replayed or live. */
  agent?: string;
  executionId?: string;
  ward?: WardEventPayload;
  delegation?: DelegationPayload;
  executionTelemetry?: ExecutionTelemetry;
  goalPlan?: GoalPlanEvent;
  goalProgress?: GoalProgress;
  steering?: SteeringEvent;
  memoryRecall?: MemoryRecallContext;
  managedJob?: components["schemas"]["ManagedJob"];
  /** The event's own time (the contract's `timestamp`: the row's created_at
   *  on replay, the event's time live) — the ordering fact for decisions,
   *  independent of when a frame arrives. */
  timestamp?: string;
  /** Informational estimate: true while the connection's replay window is
   *  open (frames right after `open`, until they fall quiet), false for the
   *  live tail. A heuristic, not provenance — nothing orders by it. */
  replayed?: boolean;
  receivedAt: number;
};

// Live-view bound: the transcript is the durable truth; the stream is
// a bounded volatile view. The dedupe set is bounded too: the last 1000
// ids (the view holds 200; every connection's replay is collected fresh
// — see onopen — so older ids never need to be remembered).
const MAX_EVENTS = 200;
const MAX_HANDOFFS = 200;

function hasHandoff(event: TimelineEvent): boolean {
  return event.kind === 'delegation_completed' && !!event.delegation?.handoff;
}
const MAX_SEEN_IDS = 1000;
// A (re)connection opens with the daemon's durable replay from the first
// event, paged and flushed in bursts, then the live tail. The DISPLAY view
// is rebuilt from the replay: frames are collected in a buffer and
// published once they go quiet for REPLAY_QUIET_MS (the end of the
// replay), or at the latest after REPLAY_MAX_MS — a stream whose frames
// never fall quiet still publishes and continues live. Consumers never
// see an empty view or the OLDEST history flash by during a reconnect.
// Consumers that must see EVERY frame (the session entity's state
// refresh) use
// onFrame(), which is fed before any display bound applies.
const REPLAY_QUIET_MS = 150;
const REPLAY_MAX_MS = 2000;

export function sessionEventsUrl(sessionId: string): string {
  return `/api/sessions/${encodeURIComponent(sessionId)}/events`;
}

export function createTimeline() {
  let events = $state<TimelineEvent[]>([]);
  // Ordinary work traffic must not evict the last delegation receipts.
  let handoffs = $state<TimelineEvent[]>([]);
  // Keep one latest phase per execution independently of the bounded
  // display history. Reconnect rebuilds this map in durable event order.
  let executionTelemetry = $state<Record<string, ExecutionTelemetry>>({});
  let replayTelemetry: Record<string, ExecutionTelemetry> = {};
  type ContextSnapshot = { usage: ContextUsage; measurement: TimelineEvent; reclaim?: TimelineEvent; model?: string };
  let contextSnapshots = $state<Record<string, ContextSnapshot>>({});
  let replayContexts: Record<string, ContextSnapshot> = {};

  let goalPlan = $state<GoalPlan | undefined>();
  let replayPlan: GoalPlan | undefined;
  let goalProgress = $state<GoalProgress | undefined>();
  let replayProgress: GoalProgress | undefined;
  let queuedDelegations = $state<Record<string, DelegationPayload>>({});
  let replayQueue: Record<string, DelegationPayload> = {};
  let steering = $state<Record<string, SteeringRecord>>({});
  let replaySteering: Record<string, SteeringRecord> = {};
  // Automatic context belongs to its user message, even after older work
  // frames leave the bounded display list.
  let memoryRecalls = $state<Record<string, MemoryRecallContext>>({});
  let replayMemoryRecalls: Record<string, MemoryRecallContext> = {};
  let connected = $state(false);
  // A root execution ID is reused. Keep one live goal and never put its
  // answer prefix in the replay buffer or the work timeline.
  let answer = $state<components["schemas"]["AgentAnswerPreview"]>();
  let answerExecution: string | undefined;
  let answerStarted: Stamp | null = null;
  let source: EventSource | null = null;
  let generation = 0;
  let replaying = false;
  let replay: TimelineEvent[] = [];
  let replayStartedAt = 0;
  let quietTimer: ReturnType<typeof setTimeout> | null = null;
  const seen = new RecentIds(MAX_SEEN_IDS);
  const frameListeners = new Set<(ev: TimelineEvent) => void>();

  function endReplay() {
    // Runs from the quiet timer OR from the replay_done listener — which
    // arrives while the last frame's timer is still pending: clear it, or
    // it would run endReplay again ~150 ms later and wipe the view.
    if (quietTimer !== null) clearTimeout(quietTimer);
    quietTimer = null;
    replaying = false;
    // The replayed view = the LAST MAX_EVENTS replayed frames.
    events = replay.slice(-MAX_EVENTS);
    handoffs = replay.filter(hasHandoff).slice(-MAX_HANDOFFS);
    contextSnapshots = replayContexts;
    replayContexts = {};
    executionTelemetry = replayTelemetry;
    replayTelemetry = {};
    goalPlan = replayPlan;
    replayPlan = undefined;
    goalProgress = replayProgress;
    replayProgress = undefined;
    queuedDelegations = replayQueue;
    replayQueue = {};
    steering = replaySteering;
    replaySteering = {};
    memoryRecalls = replayMemoryRecalls;
    replayMemoryRecalls = {};
    replay = [];
  }
  function scheduleReplayEnd() {
    if (quietTimer !== null) clearTimeout(quietTimer);
    const remaining = REPLAY_MAX_MS - (Date.now() - replayStartedAt);
    quietTimer = setTimeout(endReplay, Math.max(0, Math.min(REPLAY_QUIET_MS, remaining)));
  }
  function push(ev: TimelineEvent) {
    if (!seen.add(ev.id)) return; // reconnect replay dedupe
    if (ev.kind === 'session' && ev.executionId) {
      if (ev.text.startsWith('goal: ')) {
        answerExecution = ev.executionId;
        answerStarted = parseStamp(ev.timestamp);
        answer = undefined;
      } else if (ev.executionId === answerExecution) {
        answerExecution = undefined;
        answer = undefined;
      }
    }
    ev.replayed = replaying; // tagged before consumers see it
    // Every consumer sees every new frame, before any display bound.
    for (const listener of frameListeners) listener(ev);
    if (ev.executionId && ev.executionTelemetry) {
      if (replaying) replayTelemetry[ev.executionId] = ev.executionTelemetry;
      else executionTelemetry = { ...executionTelemetry, [ev.executionId]: ev.executionTelemetry };
    }
    const isReclaim = ev.kind === 'compaction_triggered' && ev.compaction;
    if (isReclaim || (ev.kind === 'agent_step' && parseContextLine(ev.text))) {
      const key = ev.executionId || ev.agent || 'root';
      const contexts = replaying ? replayContexts : contextSnapshots;
      const previous = contexts[key];
      const next = new Map<string, ContextUsage>();
      if (previous) next.set(key, previous.usage);
      if (isReclaim) {
        const budget = /tokens of the model's (\d+)/.exec(ev.text)?.[1];
        next.set(key, { context: isReclaim.tokens_after, beforeReclaim: isReclaim.tokens_before,
          budget: budget ? Number(budget) : previous?.usage.budget, thinking: true });
      } else {
        applyContextEvent(next, ev);
        const parsed = parseContextLine(ev.text);
        if (parsed?.thinking && parsed.budget === undefined && ev.text.includes(' · model ')) {
          const value = next.get(key);
          if (value) value.budget = undefined;
        }
      }
      const usage = next.get(key);
      if (usage) {
        const snapshot = { usage, measurement: ev, reclaim: isReclaim || ev.text.startsWith('engine: reclaim ') ? ev : previous?.reclaim,
          model: / · model (.+)$/.exec(ev.text)?.[1] ?? ev.executionTelemetry?.model ?? (replaying ? replayTelemetry[key]?.model : executionTelemetry[key]?.model) ?? previous?.model };
        if (replaying) replayContexts[key] = snapshot;
        else contextSnapshots = { ...contextSnapshots, [key]: snapshot };
      }
    }
    if (ev.goalPlan?.plan) {
      if (replaying) replayPlan = ev.goalPlan.plan;
      else goalPlan = ev.goalPlan.plan;
    }
    if (ev.goalProgress) {
      if (replaying) replayProgress = ev.goalProgress;
      else goalProgress = ev.goalProgress;
    }
    if (ev.steering) {
      if (replaying) replaySteering = applySteering(replaySteering, ev.steering);
      else steering = applySteering(steering, ev.steering);
    }
    if (ev.kind === 'memory_recall_context' && ev.memoryRecall?.goal_message_id) {
      const id = ev.memoryRecall.goal_message_id;
      if (replaying) replayMemoryRecalls[id] = ev.memoryRecall;
      else memoryRecalls[id] = ev.memoryRecall;
    }
    if (ev.delegation?.call_id && (ev.kind === 'delegation_queued' || ev.kind === 'delegation_dequeued' || ev.kind === 'delegation_started')) {
      const queue = replaying ? replayQueue : { ...queuedDelegations };
      if (ev.kind === 'delegation_queued') queue[ev.delegation.call_id] = ev.delegation;
      else delete queue[ev.delegation.call_id];
      if (!replaying) queuedDelegations = queue;
    }
    if (replaying) {
      replay.push(ev);
      scheduleReplayEnd();
      return;
    }
    if (hasHandoff(ev)) handoffs = [...handoffs, ev].slice(-MAX_HANDOFFS);
    events = [...events, ev];
    if (events.length > MAX_EVENTS) {
      events = events.slice(events.length - MAX_EVENTS);
    }
  }

  /** Connect to the session's event stream (replaces any prior one). */
  function connect(sessionId: string) {
    close();
    const mine = ++generation;
    const es = new EventSource(sessionEventsUrl(sessionId));
    source = es;
    const handle = (kind: string) => (msg: MessageEvent<string>) => {
      if (mine !== generation) return; // stale connection
      try {
        const raw = JSON.parse(msg.data) as {
          id?: string;
          kind?: string;
          text?: string;
          timestamp?: unknown;
          agent?: string;
          execution_id?: string;
          ward?: WardEventPayload;
          delegation?: DelegationPayload;
          execution_telemetry?: ExecutionTelemetry;
          compaction?: components["schemas"]["CompactionStats"];
          goal_plan?: GoalPlanEvent;
          goal_progress?: GoalProgress;
          steering?: SteeringEvent;
          memory_recall_context?: MemoryRecallContext;
          managed_job?: components["schemas"]["ManagedJob"];
          artifact?: components["schemas"]["ArtifactReceipt"];
        };
        push({
          id: raw.id ?? `${kind}-${msg.lastEventId || Math.random()}`,
          kind: raw.kind ?? kind,
          text: raw.text ?? "",
          agent: raw.agent,
          executionId: raw.execution_id,
          ward: raw.ward,
          delegation: raw.delegation,
          executionTelemetry: raw.execution_telemetry,
          compaction: raw.compaction,
          goalPlan: raw.goal_plan,
          goalProgress: raw.goal_progress,
          steering: raw.steering,
          memoryRecall: raw.memory_recall_context,
          managedJob: raw.managed_job,
          artifact:raw.artifact,
          timestamp: typeof raw.timestamp === "string" ? raw.timestamp : undefined,
          receivedAt: Date.now(),
        });
      } catch {
        /* malformed frame: skip; the durable stream is the truth */
      }
    };
    es.addEventListener("chat_delta", (event) => {
      if (mine !== generation || replaying || !connected || !answerExecution) return;
      try {
        const raw = JSON.parse((event as MessageEvent<string>).data) as components["schemas"]["TimelineEvent"];
        const preview = raw.agent_answer;
        const at = parseStamp(raw.timestamp);
        if (raw.kind !== "chat_delta" || raw.session_id !== sessionId || raw.execution_id !== answerExecution ||
            !at || !answerStarted || stampBefore(at, answerStarted) ||
            !preview || typeof preview.goal_message_id !== "string" || !preview.goal_message_id ||
            typeof preview.content !== "string" || !preview.content || preview.content.length > 8192) return;
        if (answer && (answer.goal_message_id !== preview.goal_message_id || !preview.content.startsWith(answer.content))) return;
        answer = preview;
      } catch {
        // Malformed previews have no effect on the transcript.
      }
    });
    const kinds: TimelineEventKind[] = [
      "session",
      "agent_step",
      "surface_published",
      "artifact_published",
      "tool_call",
      "delegation",
      "delegation_queued",
      "delegation_dequeued",
      "delegation_started",
      "delegation_completed",
      "execution_telemetry",
      "goal_progress",
      "plan_created",
      "plan_updated",
      "plan_step_started",
      "plan_step_completed",
      "plan_step_failed",
      "plan_step_cancelled",
      "hook_decision",
      "compaction_triggered",
      "alaya_tool_invoked",
      "memory_recall_context",
      "managed_job",
      "ward_entered",
      "ward_created",
    ];
    for (const k of kinds) es.addEventListener(k, handle(k) as EventListener);
    // The replay boundary is ON THE WIRE (web-replay-parity D-W1): one
    // `replay_done` control frame after the durable history — not a
    // TimelineEvent, so it never reaches push(). The quiet timer stays
    // as the bound for a daemon that does not send it.
    es.addEventListener("replay_done", (() => {
      if (mine !== generation || !replaying) return;
      endReplay();
    }) as EventListener);
    es.onopen = () => {
      if (mine !== generation) return;
      // Every (re)connection starts with the durable replay from the
      // first event: collect it fresh (a bounded `seen` could not tell a
      // long session's oldest replayed events from new ones) and publish
      // it once the daemon marks the boundary — until then the previous
      // view stays.
      answer = undefined;
      answerExecution = undefined;
      replaying = true;
      replay = [];
      replayTelemetry = {};
      replayContexts = {};
      replayPlan = undefined;
      replayProgress = undefined;
      replayQueue = {};
      replaySteering = {};
      replayMemoryRecalls = {};
      replayStartedAt = Date.now();
      seen.clear();
      scheduleReplayEnd();
      connected = true;
    };
    es.onerror = () => {
      // EventSource auto-reconnects; a dead daemon just pauses the view.
      if (mine === generation) {
        connected = false;
        answer = undefined;
        answerExecution = undefined;
      }
    };
  }

  /** Close the stream and drop the volatile view. */
  function close() {
    generation++;
    answer = undefined;
    answerExecution = undefined;
    connected = false;
    replaying = false;
    replay = [];
    if (quietTimer !== null) {
      clearTimeout(quietTimer);
      quietTimer = null;
    }
    if (source) {
      source.close();
      source = null;
    }
    events = [];
    handoffs = [];
    executionTelemetry = {};
    replayTelemetry = {};
    contextSnapshots = {};
    replayContexts = {};
    goalPlan = undefined;
    goalProgress = undefined;
    replayPlan = undefined;
    queuedDelegations = {};
    replayQueue = {};
    steering = {};
    replaySteering = {};
    memoryRecalls = {};
    replayMemoryRecalls = {};
    seen.clear();
  }

  /** Observe every NEW frame (after dedupe), independent of the display
   *  bound — for consumers whose correctness must not depend on the
   *  200-frame view (the session entity's run-start refresh). Returns an off
   *  function. Listeners are not called for frames that arrived before
   *  they subscribed (a replay re-delivers those, deduped by id). */
  function onFrame(listener: (ev: TimelineEvent) => void): () => void {
    frameListeners.add(listener);
    return () => { frameListeners.delete(listener); };
  }

  return {
    connect,
    close,
    onFrame,
    get answer() { return answer; },
    get memoryRecalls() {
      return memoryRecalls;
    },
    get events() {
      return events;
    },
    get handoffs() {
      return handoffs;
    },
    get contextSnapshots() { return contextSnapshots; },
    get executionTelemetry() {
      return executionTelemetry;
    },
    get goalPlan() {
      return goalPlan;
    },
    get goalProgress() { return goalProgress; },
    get queuedDelegations() {
      return queuedDelegations;
    },
    get steering() { return steering; },
    get connected() {
      return connected;
    },
  };
}

export type Timeline = ReturnType<typeof createTimeline>;
