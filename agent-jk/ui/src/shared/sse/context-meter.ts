// Context usage per execution, derived from the live timeline — the data
// the context meter renders. Pure: no store access, no DOM; unit-tested.
//
// The engine emits one `agent_step` at the start of EVERY model call
// (mw_reclaim.go): "engine: thinking · context 82912 est · budget 984576".
// Reclaim lines ("engine: reclaim 2597 -> 1071 est") follow a compaction
// and update the number. Both are parsed here; nothing else is inferred.

export type ContextUsage = {
  /** Last context estimate for this execution, in tokens. */
  context: number;
  /** The input budget the engine enforces; undefined when none is configured. */
  budget?: number;
  /** Context before the most recent reclaim, when one happened. */
  beforeReclaim?: number;
  /** True while the execution is between its start line and its next tool row. */
  thinking: boolean;
};

const THINK_RE = /^engine: thinking · context (\d+) est(?: · budget (\d+))?(?: · model .+)?$/;
const RECLAIM_RE = /^engine: reclaim (\d+) -> (\d+) est/;

/** Parse one engine line; returns a partial update or null when unrelated. */
export function parseContextLine(text: string): { context: number; budget?: number; beforeReclaim?: number; thinking?: boolean } | null {
  const t = THINK_RE.exec(text);
  if (t) {
    const budget = t[2] ? Number(t[2]) : undefined;
    return { context: Number(t[1]), budget, thinking: true };
  }
  const r = RECLAIM_RE.exec(text);
  if (r) return { context: Number(r[2]), beforeReclaim: Number(r[1]) };
  return null;
}

/** Fold one timeline event into the usage map. Mutates `into` for the
 *  per-frame hot path; callers pass a fresh Map when they need immutability. */
/** The subset of a timeline event the meter reads. The SSE store exposes
 *  `executionId` (camelCase); the wire and the durable rows use
 *  `execution_id`. Both are accepted so the derivation works on either. */
export type MeterEvent = { kind: string; text?: string; executionId?: string; execution_id?: string; agent?: string };

/** The execution an event belongs to under either naming. */
function execKey(ev: MeterEvent): string | undefined {
  return ev.executionId ?? ev.execution_id;
}

export function applyContextEvent(into: Map<string, ContextUsage>, ev: MeterEvent): void {
  if (ev.kind !== "agent_step" || typeof ev.text !== "string") return;
  const update = parseContextLine(ev.text);
  if (!update) return;
  const key = execKey(ev) || ev.agent || "root";
  const prev = into.get(key) ?? { context: 0, thinking: false };
  into.set(key, {
    ...prev,
    context: update.context,
    budget: update.budget ?? prev.budget,
    beforeReclaim: update.beforeReclaim ?? prev.beforeReclaim,
    thinking: update.thinking ?? prev.thinking,
  });
}

/** A tool_call row for an execution ends its "thinking" phase. */
export function endThinking(into: Map<string, ContextUsage>, ev: MeterEvent): void {
  if (ev.kind !== "tool_call" && ev.kind !== "delegation_completed" && ev.kind !== "session") return;
  const key = execKey(ev) || ev.agent || "root";
  const u = into.get(key);
  if (u) into.set(key, { ...u, thinking: false });
}

/** Derive the usage map from a full event list (replay + live). */
export function deriveContextUsage(events: ReadonlyArray<MeterEvent>): Map<string, ContextUsage> {
  const out = new Map<string, ContextUsage>();
  for (const ev of events) {
    applyContextEvent(out, ev);
    endThinking(out, ev);
  }
  return out;
}

/** Meter fraction 0..1; undefined when there is nothing to measure against. */
export function contextFraction(u: ContextUsage | undefined): number | undefined {
  if (!u || !u.budget || u.budget <= 0 || u.context <= 0) return undefined;
  return Math.min(1, u.context / u.budget);
}

/** Compact token label: 984576 → "984K", 64000 → "64K", 900 → "900". */
export function fmtTokensShort(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n % 1_000_000 === 0 ? 0 : 1)}M`;
  if (n >= 1000) return `${Math.round(n / 1000)}K`;
  return String(n);
}
