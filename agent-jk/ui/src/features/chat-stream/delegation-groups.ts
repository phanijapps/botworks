/**
 * The slideout's view of a delegation (40a, 40c): one group per launch —
 * the call that started a child, the child's rows, and the report. Split
 * from `steps.ts` (the step tree) so each file keeps to one reason to
 * change.
 */

import { isDelegationLaunch, delegationTarget, RUN_DELEGATE_TOOL, WAIT_DELEGATE_TOOL } from './delegation.ts';
import type { ChatMessage } from '../../shared/api/client';
import { parseCalls } from './steps.ts';

/** One delegation as the thread shows it: the root's delegation call
 *  (`delegate_agent` or a per-agent `delegate_<agent>` tool), the agent it
 *  went to, the child's rows, and the report. */
export type DelegationGroup = {
  callId: string;
  agent: string;
  task: string;
  /** The child's execution when its rows carry it ("" on legacy rows). */
  executionId: string;
  /** The intent row (the root's assistant row carrying the call). */
  intent: ChatMessage;
  /** The child's rows: its tool-call intents and their results. */
  rows: ChatMessage[];
  /** The report the root received (the call's tool result). */
  report: string;
  /** True once the result row has landed. */
  done: boolean;
};

/**
 * delegationGroups derives one group per `delegate_agent` call from a
 * turn's rows. The child's rows are those between the intent and the
 * call's result; with attribution, rows carrying the child's execution
 * id join the group wherever they sit. Works for transcripts that
 * predate attribution (the intent's arguments name the agent).
 */
export function delegationGroups(rows: ChatMessage[]): DelegationGroup[] {
  const groups: DelegationGroup[] = [];
  const byCall = new Map<string, DelegationGroup>();
  const waits = new Map<string, string>(); // a `delegate_wait` call id → the child it waits on
  for (const m of rows) {
    if (m.role === "assistant" && m.tool_calls) {
      let isDelegateIntent = false;
      for (const c of parseCalls(m)) {
        if (c.name === WAIT_DELEGATE_TOOL && c.args.id) waits.set(c.id, String(c.args.id));
        if (!isDelegationLaunch(c.name)) continue;
        isDelegateIntent = true;
        const g: DelegationGroup = {
          callId: c.id,
          agent: delegationTarget(c.name, c.args) || "agent",
          task: String(c.args.task ?? ""),
          executionId: "",
          intent: m,
          rows: [],
          report: "",
          done: false,
        };
        groups.push(g);
        byCall.set(c.id, g);
      }
      if (isDelegateIntent) continue; // the root's intent row is not a child row
    }
    if (m.role === "tool" && m.tool_name === WAIT_DELEGATE_TOOL) {
      // `karta delegate wait ID` returned (40): the child's answer is the
      // report of the group it waited on, bound by the child's id.
      // The child waited on: the call's argument, else the result itself
      // (a script's bridged wait, or a page that starts after the call).
      const waited = (m.tool_call_id ? waits.get(m.tool_call_id) : undefined) ?? /^exec-child-[\w-]+/.exec(m.content ?? "")?.[0];
      const open = groups.filter((x) => !x.done && x.executionId === "");
      const g = (waited ? groups.find((x) => x.executionId === waited) : undefined) ?? (open.length === 1 ? open[0] : undefined);
      if (g && waited) g.executionId = g.executionId || waited;
      if (g && !/^exec-child-\S+\s+\S+:\s+still running/.test(m.content ?? "")) {
        g.report = m.content ?? "";
        g.done = true;
      }
      continue;
    }
    if (m.role === "tool" && isDelegationLaunch(m.tool_name)) {
      // The launch's result row: by its call id when supplied (an unknown
      // id matches nothing — never another delegation's result); legacy
      // rows without ids take the most recent group still waiting. The
      // seam's `delegate_run` only ACKNOWLEDGES (40): it names the child's
      // execution, and the report is the child's answer (`wait`, or its
      // last tool-free row).
      const g = m.tool_call_id ? byCall.get(m.tool_call_id) : [...groups].reverse().find((x) => !x.done);
      if (g) {
        if (m.tool_name === RUN_DELEGATE_TOOL && /exec-child-[\w-]+/.test(m.content ?? "")) {
          g.executionId = /exec-child-[\w-]+/.exec(m.content ?? "")![0];
        } else {
          g.report = m.content ?? "";
          g.done = true;
        }
      }
      continue;
    }
    if (m.role !== "user" && m.role !== "assistant" && m.role !== "tool") continue;
    if (m.agent === "root") continue; // the root's own rows never join a delegation
    if (m.agent || m.execution_id) {
      // ATTRIBUTED: only an exact agent match (and execution match once
      // bound) joins — a mismatched row is left out rather than shown
      // under another agent's pill.
      // the launch that names this execution first; else the open launch to this agent that owns no child yet
      const g = (m.execution_id ? groups.find((x) => x.agent === m.agent && x.executionId === m.execution_id) : undefined)
        ?? groups.find((x) => x.agent === m.agent && x.executionId === "" && !x.done);
      if (!g) continue;
      if (!g.executionId && m.execution_id) g.executionId = m.execution_id;
      g.rows.push(m);
      if (m.role === "assistant" && !m.tool_calls && (m.content ?? "").trim() !== "" && !g.done) {
        g.report = m.content ?? ""; // the child's answer is its last tool-free row (40)
        g.done = true;
      }
      continue;
    }
    // LEGACY (no agent, no execution): adjacency — the most recent
    // group still waiting for its result. Overlapping legacy
    // delegations cannot be told apart beyond this.
    const open = [...groups].reverse().find((x) => !x.done);
    if (open) open.rows.push(m);
  }
  return groups;
}
