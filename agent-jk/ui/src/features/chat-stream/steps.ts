// The step tree: turns the flat transcript into the shape a human
// reads — each assistant tool-call TURN is one STEP (verb + object +
// outcome); consecutive same-tool steps merge into a GROUP; a
// delegation's child turns nest under it. Pure derivation over
// messages — no contract, no backend. Pairing: intent rows carry
// tool_calls (ids), result rows carry tool_call_id.
import type { ChatMessage } from "../../shared/api/client";
import { isDelegationLaunch, isDelegationTool, delegationTarget, normalizeDelegation } from './delegation.ts';

export type ToolCall = {
  id: string;
  name: string;
  args: Record<string, unknown>;
};

export type CallOutcome = {
  callId: string;
  output: string;
  isError: boolean;
};

export type Step = {
  key: string;
  /** Tool name (raw) — the friendly verb derives from it. */
  tool: string;
  /** The acting agent ("root" or a sub-agent's name); "" on legacy rows
   *  (no attribution) — read as root, nested by adjacency. */
  agent: string;
  /** The execution the step ran under (child executions bind to their
   *  delegation; "" on legacy rows). */
  executionId: string;
  calls: ToolCall[];
  outcomes: CallOutcome[];
  /** Plan narration the model attached to the turn (folded detail). */
  narration: string;
  /** The turn's reasoning (folded detail — the brain). */
  reasoning: string;
  /** Delegation children: steps that ran under this delegate call. */
  children: Step[];
  /** Consecutive same-tool steps merged into this one. */
  merged: number;
  /** True while the step is the live (in-flight) turn. */
  live: boolean;
  /** A row the person's message adds to the Log (U1): the `/` pick, or the
   *  skills offered to the model. No call behind it — the row remembers. */
  skill?: { kind: 'pick' | 'offer'; name?: string; names?: string[]; tier?: number; notUsed?: boolean };
};

// ── skills (U1) ────────────────────────────────────────────────────────────
// A skill command is `karta skill <verb> …` inside the shell tool's command.
// Its result says whether it happened: a refusal comes back as
// `[<code>] skill_<verb>: …`, a load as a body under a `Skill: ` header — so
// a skill call is never judged by the generic error test, which reads neither.

export type SkillCall = { kind: 'search' | 'load' | 'read' | 'list'; name?: string; path?: string; query?: string };

/** The skill command a call carries, or null when it is none. */
export function skillCall(c: ToolCall | undefined): SkillCall | null {
  const command = typeof c?.args?.command === 'string' ? c.args.command.trim() : '';
  const m = /^karta skill (search|load|read|list)\b\s*(.*)$/s.exec(command);
  if (!m) return null;
  const rest = m[2].trim();
  if (m[1] === 'search') return { kind: 'search', query: rest };
  if (m[1] === 'list') return { kind: 'list' };
  const [name, ...path] = rest.split(/\s+/);
  return { kind: m[1] as 'load' | 'read', name, path: path.join(' ') || undefined };
}

/** A skill command's refusal — `[<code>] skill_<verb>: …`, whatever the code. */
export function isSkillRefusal(output: string): boolean {
  return /^\[[a-z_]+\] skill_(?:load|read|search|list):/.test(output.trim());
}

/** Whether a step is a skill's: one of the person's rows, or a skill command. */
export function isSkillStep(s: Step): boolean {
  return !!s.skill || !!skillCall(s.calls[0]);
}

/** The hint beside a step: the Log's "by you" and "not used", a refused skill
 *  call, or the call's own outcome. */
export function stepHint(s: Step): string {
  if (s.skill?.kind === 'pick') return 'by you';
  if (s.skill?.kind === 'offer') {
    return [s.skill.tier === 2 ? 'decision model' : '', s.skill.notUsed ? 'not used' : ''].filter(Boolean).join(' · ');
  }
  if (skillCall(s.calls[0]) && s.outcomes.length) {
    const refused = s.outcomes.filter((o) => o.isError || isSkillRefusal(o.output)).length;
    if (refused > 0) return refused === s.outcomes.length ? 'refused' : `${refused} refused`;
  }
  return outcomeHint(s.tool, s.outcomes);
}

/** How many rows the Log lists for what a person's row remembers. */
export function skillRowCount(m: ChatMessage | null | undefined): number {
  const s = m?.skills;
  if (!s) return 0;
  return (s.picked ? 1 : 0) + (s.offered?.length ? 1 : 0);
}

/** The act a skill call performed — or, when its result says it did not, the
 *  attempt: a refused load is never drawn as a load. */
function describeSkillCall(c: ToolCall, outcome?: CallOutcome): { verb: string; object: string } {
  const sk = skillCall(c);
  if (!sk) return { verb: '', object: '' };
  const refused = !!outcome && (outcome.isError || isSkillRefusal(outcome.output));
  const file = sk.path ? `${sk.name}/${sk.path}` : (sk.name ?? '');
  switch (sk.kind) {
    case 'search': return { verb: 'Searched skills', object: shortCmd(sk.query ?? '') };
    case 'list': return { verb: 'Listed skills', object: '' };
    case 'load': return { verb: refused ? 'Could not load skill' : 'Loaded skill', object: sk.name ?? '' };
    case 'read': return { verb: refused ? 'Could not read' : 'Read', object: file };
  }
}

/** Friendly verb + object for a tool call (the readable top level). */
export function describeCall(call: ToolCall, outcome?: CallOutcome): { verb: string; object: string } {
  const a = call.args ?? {};
  const s = (v: unknown) => (typeof v === "string" ? v : "");
  // The call that starts a delegation (`delegate_agent`, `delegate_run`,
  // `delegate_<agent>`) sits outside the name switch; the verbs that act
  // on a started child (40) read as what they do.
  if (isDelegationLaunch(call.name)) {
    return { verb: "Delegated", object: [delegationTarget(call.name, a), s(a.task) ? `— ${taskGist(s(a.task), 60)}` : ""].filter(Boolean).join(" ") };
  }
  if (isDelegationTool(call.name)) {
    const who: Record<string, string> = { delegate_wait: "Waited for", delegate_status: "Checked", delegate_cancel: "Cancelled", delegate_read: "Read" };
    return { verb: who[call.name] ?? "Checked", object: s(a.id) ? `delegation ${s(a.id).replace(/^exec-child-/, "").slice(0, 24)}` : "a delegation" };
  }
  if (skillCall(call)) return describeSkillCall(call, outcome);
  switch (call.name) {
    case "ward_use":
    case "wards":
      return { verb: "Entered ward", object: s(a.name) || "vault" };
    case "ward_create":
      return { verb: "Created ward", object: s(a.name) };
    case "read":
    case "ward_read":
      return { verb: "Read", object: shortPath(s(a.path) ?? s(a.file)) };
    case "write":
    case "ward_write":
      return { verb: "Wrote", object: shortPath(s(a.path) ?? s(a.file)) };
    case "ward_list":
      return { verb: "Listed", object: "ward files" };
    case "shell":
    case "ward_shell":
      return { verb: "Ran", object: shortCmd(s(a.command)) };
    case "memory_remember":
      return { verb: "Remembered", object: "to memory" };
    case "knowledge_connect": {
      const parsed = outcome && !outcome.isError ? parseConnectOutcome(outcome.output) : null;
      const created = parsed?.created ?? [];
      return { verb: "Connected", object: [s(a.from), "→", s(a.to), s(a.type)].filter(Boolean).join(" ") + (created.length ? ` (created ${created.join(", ")})` : "") };
    }
    case "memory_recall":
      return { verb: "Recalled", object: "from memory" };
    case "knowledge_connect":
      return { verb: "Linked", object: "knowledge" };
    case "clock.now":
      return { verb: "Checked", object: "the time" };
    case "echo":
      return { verb: "Echoed", object: shortCmd(s(a.text)) };
    default:
      if (call.name.startsWith("mcp_")) {
        if (call.name.includes("news")) return { verb: "Searched news", object: shortCmd(s(a.query)) };
        if (call.name.includes("fetch")) return { verb: "Fetched", object: shortCmd(s(a.url) ?? s(a.query)) };
        if (call.name.includes("search") || call.name.includes("llm_context")) return { verb: "Searched the web", object: shortCmd(s(a.query)) };
        return { verb: "Called", object: call.name.replace(/^mcp_/, "") };
      }
      return { verb: "Called", object: call.name };
  }
}

/** Outcome hint for a finished call (one word / number beside the verb). */
export function outcomeHint(tool: string, outcomes: CallOutcome[]): string {
  if (outcomes.length === 0) return "";
  const errs = outcomes.filter((o) => o.isError).length;
  if (errs === outcomes.length) return "error";
  if (errs > 0) return `${errs} error${errs > 1 ? "s" : ""}`;
  const last = outcomes[outcomes.length - 1].output;
  switch (true) {
    case tool === "shell" || tool === "ward_shell":
      if (/\[exit: /.test(last) && !/\[exit: exit status 0\]/.test(last)) return "non-zero exit";
      if (/\[timeout/.test(last)) return "timed out";
      const t = /\[(\d+(?:\.\d+)?(?:ms|s)) in /.exec(last);
      return t ? `exit 0 · ${t[1]}` : "exit 0";
    case tool === "write" || tool === "ward_write":
      return "ok";
    case tool.startsWith("mcp_"):
      if (/no results|bot detection|blocked/i.test(last)) return "no results";
      return "results";
    case isDelegationTool(tool):
      return "done";
    case tool === "read" || tool === "ward_read":
      return `${last.length} chars`;
    case tool === "ward_list":
      return `${last.split("\n").filter(Boolean).length} entries`;
    default:
      return "ok";
  }
}

function shortPath(p: string): string {
  if (!p) return "";
  const parts = p.split("/");
  return parts.length > 2 ? "…/" + parts.slice(-2).join("/") : p;
}

function shortCmd(c: string): string {
  if (!c) return "";
  const first = c.split("\n")[0];
  return first.length > 48 ? first.slice(0, 48) + "…" : first;
}

export function parseCalls(m: ChatMessage): ToolCall[] {
  if (!m.tool_calls) return [];
  try {
    const raw = JSON.parse(m.tool_calls) as Array<{ id?: string; function?: { name?: string; arguments?: string } }>;
    return raw.map((c, i) => {
      let args: Record<string, unknown> = {};
      try {
        args = JSON.parse(c.function?.arguments ?? "{}") as Record<string, unknown>;
      } catch {
        /* malformed args: describe by name only */
      }
      return normalizeDelegation({ id: c.id ?? `call-${m.id}-${i}`, name: c.function?.name ?? "tool", args });
    });
  } catch {
    return [];
  }
}

/**
 * buildSteps derives the step tree from transcript rows. Consecutive
 * same-tool steps merge (count + merged outcomes); a delegation's
 * children (rows that follow until the delegate's result lands) nest
 * under it. `liveTurnId` marks the in-flight turn's step as live.
 */
export function buildSteps(messages: ChatMessage[], liveTurnId?: string): Step[] {
  const byCall = new Map<string, CallOutcome[]>();
  for (const m of messages) {
    if (m.role !== "tool" || !m.tool_call_id) continue;
    const list = byCall.get(m.tool_call_id) ?? [];
    list.push({ callId: m.tool_call_id, output: m.content ?? "", isError: /^(error|shell:|read:|write:)/i.test(m.content ?? "") });
    byCall.set(m.tool_call_id, list);
  }
  // U1: what the person's row remembers leads the Log — the pick, then the
  // offer, marked "not used" when none of the skills it named was loaded.
  const lead: Step[] = [];
  const person = messages.find((m) => m.role === "user" && m.skills);
  if (person?.skills) {
    const row = (kind: 'pick' | 'offer', extra: Partial<NonNullable<Step['skill']>>): Step => ({
      key: `${person.id}:${kind}`, tool: `skill_${kind}`, agent: '', executionId: person.execution_id ?? '', calls: [], outcomes: [],
      narration: '', reasoning: '', children: [], merged: 1, live: false, skill: { kind, ...extra },
    });
    if (person.skills.picked) lead.push(row('pick', { name: person.skills.picked }));
    const offered = person.skills.offered ?? [];
    if (offered.length) {
      const loaded = new Set<string>();
      for (const m of messages) {
        if (m.role !== 'assistant' || !m.tool_calls) continue;
        for (const c of parseCalls(m)) {
          const sk = skillCall(c);
          const outs = byCall.get(c.id) ?? [];
          if (sk?.kind === 'load' && sk.name && outs.length && !outs.every((o) => o.isError || isSkillRefusal(o.output))) loaded.add(sk.name);
        }
      }
      lead.push(row('offer', { names: offered, tier: person.skills.tier, notUsed: !offered.some((n) => loaded.has(n)) }));
    }
  }
  const steps: Step[] = [];
  let delegate: Step | null = null;
  let pendingDelegateResultIds: string[] = [];
  // child execution → the delegation step it bound to (identity-based nesting).
  const boundDelegates = new Map<string, Step>();
  // The launch whose result names a child's execution (40c: the seam's
  // `delegate run` answers "started exec-child-…"): the child binds to it
  // by id before any agent-name match, so two children of one agent nest
  // under their own launches whatever the order of their rows.
  const launchByExec = new Map<string, Step>();
  for (const m of messages) {
    if (m.role === "assistant" && m.tool_calls) {
      const calls = parseCalls(m);
      if (calls.length === 0) continue;
      // A mixed turn (e.g. clock.now + ward_read) is named by its
      // MAJORITY tool — the stray call still lists in the expansion.
      const tally = new Map<string, number>();
      for (const c of calls) tally.set(c.name, (tally.get(c.name) ?? 0) + 1);
      let tool = calls[0].name;
      for (const [n, k] of tally) if (k > (tally.get(tool) ?? 0)) tool = n;
      const step: Step = {
        key: m.id,
        tool,
        agent: m.agent ?? "",
        executionId: m.execution_id ?? "",
        calls,
        outcomes: calls.flatMap((c) => byCall.get(c.id) ?? []),
        narration: m.content ?? "",
        reasoning: m.reasoning ?? "",
        children: [],
        merged: 1,
        live: m.id === liveTurnId,
      };
      // Nesting: an ATTRIBUTED child step binds to its delegation by
      // EXECUTION (the first delegate step to its agent that no other
      // execution has claimed yet; the binding sticks for that
      // execution), so order never matters and a root-attributed step
      // never nests. Legacy rows (no agent) keep adjacency: an open
      // delegation until its result lands.
      const openDelegate = delegate && isDelegationLaunch(delegate.tool) && pendingDelegateResultIds.length > 0 ? delegate : null;
      if (step.agent !== "root" && step.agent !== "" && step.executionId) {
        // An id match is recorded like any other, and every launch that
        // already owns a child by id is claimed: the agent-name fallback
        // (for a child whose launch's result is not in the page) never
        // takes a launch another child owns.
        let target: Step | undefined = boundDelegates.get(step.executionId) ?? launchByExec.get(step.executionId);
        if (target) {
          boundDelegates.set(step.executionId, target);
        } else {
          const claimed = new Set<Step>([...boundDelegates.values(), ...launchByExec.values()]);
          // The open delegation if it is to this agent; else the nearest
          // unclaimed delegation to this agent.
          const toAgent = (x: Step) => x.calls.some((c) => isDelegationLaunch(c.name) && delegationTarget(c.name, c.args) === step.agent);
          if (openDelegate && toAgent(openDelegate) && !claimed.has(openDelegate)) target = openDelegate;
          else target = [...steps].reverse().find((x) => toAgent(x) && !claimed.has(x));
          if (target) boundDelegates.set(step.executionId, target);
        }
        if (target) {
          target.children.push(step);
          // The live row can be a CHILD (a subagent mid-turn): its
          // delegation is the live unit of work, so the parent step is
          // what the panel shows as live — otherwise the running child
          // sits in a collapsed group with no live marker or meter.
          if (step.live) target.live = true;
        } else steps.push(step);
      } else if (step.agent === "" && openDelegate && !step.executionId) {
        // only a row with NO attribution at all (legacy): an attributed
        // root step (the one engine's runs carry their execution id) is
        // the root's own work, never another delegation's child (40c)
        openDelegate.children.push(step);
      } else if (!isDelegationTool(step.tool) && !skillCall(step.calls[0]) && !skillCall(steps[steps.length - 1]?.calls[0]) && steps.length > 0 && steps[steps.length - 1].tool === step.tool && steps[steps.length - 1].agent === step.agent && !steps[steps.length - 1].live) {
        // (a skill command never merges: each is its own row — searched, loaded, read)
        // (Delegations never merge: each is its own step with its children.)
        const prev = steps[steps.length - 1];
        prev.calls.push(...step.calls);
        prev.outcomes.push(...step.outcomes);
        prev.merged++;
        if (step.narration) prev.narration = (prev.narration + "\n" + step.narration).trim();
        if (step.reasoning) prev.reasoning = (prev.reasoning + "\n" + step.reasoning).trim();
      } else {
        steps.push(step);
        if (isDelegationLaunch(step.tool)) {
          for (const o of step.outcomes) { // the seam's acknowledgement names the child first (a refusal or an echo does not)
            const child = !o.isError ? /^started\s+(exec-child-[\w-]+)/.exec(o.output)?.[1] : undefined;
            if (child) launchByExec.set(child, step);
          }
          delegate = step;
          pendingDelegateResultIds = calls.map((c) => c.id);
        }
      }
    } else if (m.role === "tool" && m.tool_call_id && delegate) {
      pendingDelegateResultIds = pendingDelegateResultIds.filter((id) => id !== m.tool_call_id);
      if (pendingDelegateResultIds.length === 0) delegate = null;
    } else if (m.role === "user") {
      // A user row while a delegation is OPEN is the child's injected
      // context (the caller absorbs it into this turn) — it belongs to
      // the child, so the delegation stays open. A user row with no open
      // delegation starts a new turn (the caller splits there).
      if (!delegate || pendingDelegateResultIds.length === 0) delegate = null;
    }
  }
  return [...lead, ...steps];
}

/** A one-line gist of a delegated task: the engine's ward preamble
 *  ("Ward: <name> (you are hosted inside it; …)") dropped, whitespace
 *  collapsed, clamped. */
export function taskGist(task: string, max = 120): string {
  let t = (task ?? "").replace(/^Ward: [^\n]*?\)\s*[.;,:]?\s*/i, "").replace(/\s+/g, " ").trim();
  if (!t) t = (task ?? "").replace(/\s+/g, " ").trim();
  if (t.length > max) t = t.slice(0, max - 1).trimEnd() + "…";
  return t;
}

/** Tracks the delegations a turn has OPEN (a delegate intent whose result
 *  has not landed). Legacy rows may carry no call ids — such a result
 *  closes the NEWEST open call, the same nearest-open rule
 *  `delegationGroups` uses, so the two never disagree. A result whose id
 *  matches nothing is a no-op (it never consumes an unrelated call). */
export function openDelegationTracker() {
  const open: string[] = [];
  const bound = new Map<string, string>();
  return {
    openIntent(calls: ToolCall[]) {
      for (const c of calls) if (isDelegationLaunch(c.name)) open.push(c.id);
    },
    closeResult(m: ChatMessage) {
      if (m.tool_call_id) {
        const i = open.indexOf(m.tool_call_id);
        if (i >= 0) open.splice(i, 1);
        return;
      }
      if (open.length) open.pop(); // legacy result without an id → newest open
    },
    // An orphaned delegation — its child died with a daemon restart, so no
    // result row ever landed — would stay "open" forever and swallow every
    // later root answer as a tool row (2026-12-01). The caller binds each
    // open call to the child execution it started (the next row's
    // execution_id) and closes the call once that execution is terminal.
    bindExecution(callId: string, execId: string) { bound.set(callId, execId); },
    closeSettled(isTerminal: (execId: string) => boolean) {
      for (const [call, exec] of bound) if (isTerminal(exec)) {
        const i = open.indexOf(call);
        if (i >= 0) open.splice(i, 1);
        bound.delete(call);
      }
    },
    get size() {
      return open.length;
    },
  };
}

/**
 * A `memory_recall` outcome is the page of hits the tool returned,
 * marshalled as JSON. "Memories returned by recall" (memory-browse): the
 * Work tab renders exactly what the call returned — never claiming the
 * model used it. Validated: a malformed or non-page body returns null
 * and the raw text stays.
 */
export type ReturnedHit = { id: string; content: string; score: number; lanes: string[] };
const LANES = new Set(['keyword', 'vector', 'graph']);
/**
 * Strict: anything that does not look EXACTLY like the tool's page — a
 * missing or non-numeric score, lanes that are not the known lane names,
 * a duplicate record id, a record without id and content — returns null,
 * so the raw text stays and no "evidence" is invented (memory-browse
 * G2 P1-8).
 */
export function parseRecallOutcome(output: string): { hits: ReturnedHit[] } | null {
  let v: unknown;
  try {
    v = JSON.parse(output);
  } catch {
    return null;
  }
  if (v === null || typeof v !== 'object' || Array.isArray(v)) return null;
  const items = (v as { items?: unknown }).items;
  if (!Array.isArray(items)) return null;
  const hits: ReturnedHit[] = [];
  const seen = new Set<string>();
  for (const h of items) {
    if (h === null || typeof h !== 'object') return null;
    const rec = (h as { record?: unknown }).record;
    if (rec === null || typeof rec !== 'object') return null;
    const id = (rec as { id?: unknown }).id;
    const content = (rec as { content?: unknown }).content;
    if (typeof id !== 'string' || typeof content !== 'string') return null;
    const score = (h as { score?: unknown }).score;
    if (typeof score !== 'number' || !Number.isFinite(score)) return null;
    const lanes = (h as { lanes?: unknown }).lanes;
    if (!Array.isArray(lanes) || !lanes.every((l): l is string => typeof l === 'string' && LANES.has(l))) return null;
    if (seen.has(id)) return null;
    seen.add(id);
    hits.push({ id, content, score, lanes: lanes as string[] });
  }
  return { hits };
}

/** A `knowledge_connect` result is the relationship plus the endpoints the
 *  call created (distill-relations D-R2); a refusal's text carries the
 *  accepted relation types. Malformed output reads as no created endpoints. */
export function parseConnectOutcome(output: string): { created: string[] } | null {
  let v: unknown;
  try {
    v = JSON.parse(output);
  } catch {
    return null;
  }
  if (v === null || typeof v !== "object") return null;
  const created = (v as { created_endpoints?: unknown }).created_endpoints;
  if (!Array.isArray(created)) return { created: [] };
  const names: string[] = [];
  for (const c of created) {
    if (c === null || typeof c !== "object") return null;
    const name = (c as { name?: unknown }).name;
    if (typeof name !== "string") return null;
    names.push(name);
  }
  return { created: names };
}
