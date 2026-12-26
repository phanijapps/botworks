import type { ChatMessage, SessionExecution } from '../../shared/api/client';
import { isDelegationLaunch } from './delegation.ts';
import { openDelegationTracker, parseCalls } from './steps.ts';

export type ConversationTurn = { key: string; user: ChatMessage | null; rows: ChatMessage[]; answers: ChatMessage[]; live: boolean };

export function conversationTurns(msgs: ChatMessage[], executions: SessionExecution[], sessionId: string, owner?: string): ConversationTurn[] {
  const out: ConversationTurn[] = [];
  let cur: ConversationTurn | null = null;
  // OPEN delegations of the current turn: while one awaits its result,
  // a user row is the child's injected context and a tool-free assistant
  // row is a report — neither breaks the turn or poses as an answer.
  // Legacy rows arrive as "root" (no attribution), so position is the
  // only signal that a row belongs to a delegation.
  let open = openDelegationTracker();
  // Terminal child executions (the orphan sweep marks them interrupted;
  // finished ones are completed/failed). A delegation bound to one is
  // closed even without a result row.
  const terminalExecs = new Set(executions.filter((e) => e.finished_at || e.status === 'interrupted' || e.status === 'cancelled' || e.status === 'failed').map((e) => e.id));
  const executionParents = new Map(executions.map((e) => [e.id, e.parent_id]));
  const rootExecution = `exec-root-${sessionId}`;
  for (let idx = 0; idx < msgs.length; idx++) {
    const m = msgs[idx];
    const rootRow = m.execution_id === rootExecution || (m.execution_id && executionParents.has(m.execution_id)
      ? !executionParents.get(m.execution_id)
      : !m.agent || m.agent === 'root' || m.agent === owner);
    if (m.role === 'assistant' && m.tool_calls) {
      open.openIntent(parseCalls(m));
      // Bind each open delegation call to the child execution that
      // follows: the next row's execution_id is the child's.
      const next = msgs[idx + 1];
      if (next?.execution_id) for (const c of parseCalls(m)) if (isDelegationLaunch(c.name)) open.bindExecution(c.id, next.execution_id);
      open.closeSettled((exec) => terminalExecs.has(exec));
    }
    if (m.role === 'user') {
      const isChildContext = !rootRow || open.size > 0;
      if (cur && isChildContext) {
        cur.rows.push(m);
        continue;
      }
      cur = { key: m.id, user: m, rows: [], answers: [], live: false };
      open = openDelegationTracker();
      out.push(cur);
      continue;
    }
    if (!cur) continue;
    if (m.role === 'tool' && isDelegationLaunch(m.tool_name)) open.closeResult(m);
    if (m.role === 'assistant' && !m.tool_calls && (m.content || '').trim() !== '' && rootRow && open.size === 0) cur.answers.push(m);
    else cur.rows.push(m); // tool rows, intents, and sub-agent reports (shown via the delegation pills)
  }
  return out;
}
