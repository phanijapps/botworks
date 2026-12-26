/**
 * Delegation on the wire (40) and in the record (the retired engines).
 *
 *  - `delegate_run` / `delegate_wait` / `delegate_status` /
 *    `delegate_cancel` — the einohand seam's delegation verbs (40): a
 *    child is a separate execution in the parent's session; `delegate_run`
 *    is the call that starts it and carries the agent in `args.agent`.
 *  - `delegate_agent` — the dispatch form (the legacy loop, and older
 *    rows): the target agent rides the call's `agent` argument.
 *  - `delegate_<agent>` — the per-agent task tools of the retired ADK
 *    spine: the target is the name's suffix.
 *
 * einohand's model calls one tool — `bash` — and a delegation reaches the
 * transcript as a bash call whose command is `karta delegate …`; the
 * thread names such a call by its verb (normalizeDelegation) so every
 * path that reads a delegation reads this one too.
 */

export const DISPATCH_DELEGATE_TOOL = 'delegate_agent';
export const RUN_DELEGATE_TOOL = 'delegate_run';
export const WAIT_DELEGATE_TOOL = 'delegate_wait';
const DELEGATE_PREFIX = 'delegate_';

/** The seam's verbs that ACT on a started child; every other `delegate_*` name starts one. */
export const DELEGATION_ACTIONS = new Set([WAIT_DELEGATE_TOOL, 'delegate_status', 'delegate_cancel', 'delegate_read']);

/** Any delegation name: the retired engines' tools and the seam's verbs. */
export function isDelegationTool(name: string | undefined | null): boolean {
  return name === DISPATCH_DELEGATE_TOOL || (name?.startsWith(DELEGATE_PREFIX) ?? false);
}

/** True of the call that STARTS a delegation (the others act on a child). */
export function isDelegationLaunch(name: string | undefined | null): boolean {
  return name === DISPATCH_DELEGATE_TOOL || (!!name && name.startsWith(DELEGATE_PREFIX) && !DELEGATION_ACTIONS.has(name));
}

/** The agent a delegation call goes to ("" when the call names none, and for a verb that acts on a child). */
export function delegationTarget(name: string, args: Record<string, unknown> | undefined | null): string {
  if (!isDelegationLaunch(name)) return '';
  if (name === DISPATCH_DELEGATE_TOOL || name === RUN_DELEGATE_TOOL) return String(args?.agent ?? '');
  return name.slice(DELEGATE_PREFIX.length);
}

const quoted = (s: string) => s.replace(/^["']|["']$/g, '');

const DELEGATE_COMMAND = /^karta\s+delegate\s+(run|wait|status|cancel|read)\b/;

/**
 * A bash call whose command is a `karta delegate …` verb, named by that
 * verb with the agent, the task and the child's id as its arguments — the
 * shape the seam's own rows carry. Any other call passes through.
 */
export function normalizeDelegation<T extends { name: string; args: Record<string, unknown> }>(call: T): T {
  if (call.name !== 'bash') return call;
  const command = String(call.args?.command ?? '').trim();
  const verb = DELEGATE_COMMAND.exec(command)?.[1];
  if (!verb) return call;
  const args: Record<string, unknown> = {};
  const agent = /--agent\s+("[^"]*"|'[^']*'|\S+)/.exec(command);
  if (agent) args.agent = quoted(agent[1]);
  const task = /\s--\s(.*)$/s.exec(command);
  if (verb === 'run' && task) args.task = task[1].trim();
  const id = new RegExp(`delegate\\s+${verb}\\s+("[^"]*"|'[^']*'|\\S+)`).exec(command);
  if (verb !== 'run' && id) args.id = quoted(id[1]);
  return { ...call, name: `delegate_${verb}`, args };
}
