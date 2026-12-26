import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildSteps, describeCall, parseCalls } from '../../src/features/chat-stream/steps.ts';
import { delegationGroups } from '../../src/features/chat-stream/delegation-groups.ts';
import { delegationTarget, isDelegationLaunch, isDelegationTool, normalizeDelegation } from '../../src/features/chat-stream/delegation.ts';

// Delegation on the einohand seam (40): the model calls ONE tool (bash) and
// a delegation is a bash call whose command is `karta delegate …`; the
// thread names it by its verb, nests the child's steps under the call that
// started it, and reads the verbs that act on the child as what they do.

const bash = (id: string, command: string) =>
  JSON.stringify([{ id, type: 'function', function: { name: 'bash', arguments: JSON.stringify({ command, description: 'test' }) } }]);
const CHILD = 'exec-child-reviewer-1797025-1';

const rows = [
  { id: 'u1', role: 'user', content: 'review the plan', seq: 1 },
  { id: 'a1', role: 'assistant', content: '', tool_calls: bash('c1', 'karta delegate run --agent reviewer -- review the plan'), agent: '', execution_id: 'exec-root-s', seq: 2 },
  { id: 't1', role: 'tool', tool_call_id: 'c1', tool_name: 'delegate_run', content: `started ${CHILD} (reviewer)`, agent: '', execution_id: 'exec-root-s', seq: 3 },
  { id: 'k1', role: 'assistant', content: '', tool_calls: bash('k1', 'echo looking'), agent: 'reviewer', execution_id: CHILD, seq: 4 },
  { id: 'kt1', role: 'tool', tool_call_id: 'k1', tool_name: 'shell', content: 'looking', agent: 'reviewer', execution_id: CHILD, seq: 5 },
  { id: 'k2', role: 'assistant', content: 'the review: three flaws', agent: 'reviewer', execution_id: CHILD, seq: 6 },
  { id: 'a2', role: 'assistant', content: '', tool_calls: bash('c2', `karta delegate wait ${CHILD} --timeout 10`), agent: '', execution_id: 'exec-root-s', seq: 7 },
  { id: 't2', role: 'tool', tool_call_id: 'c2', tool_name: 'delegate_wait', content: 'the review: three flaws', agent: '', execution_id: 'exec-root-s', seq: 8 },
  { id: 'a3', role: 'assistant', content: 'root: done', agent: '', execution_id: 'exec-root-s', seq: 9 },
];

test('a karta delegate command is named by its verb, with the agent, the task and the child id', () => {
  const run = normalizeDelegation({ name: 'bash', args: { command: 'karta delegate run --agent reviewer -- review the plan' } });
  assert.equal(run.name, 'delegate_run');
  assert.deepEqual(run.args, { agent: 'reviewer', task: 'review the plan' });
  assert.equal(delegationTarget(run.name, run.args), 'reviewer');
  assert.equal(isDelegationLaunch(run.name), true);
  const wait = normalizeDelegation({ name: 'bash', args: { command: `karta delegate wait ${CHILD} --timeout 10` } });
  assert.equal(wait.name, 'delegate_wait');
  assert.deepEqual(wait.args, { id: CHILD });
  assert.equal(isDelegationLaunch(wait.name), false);
  // anything else is untouched — the legacy shapes included
  const legacy = normalizeDelegation({ name: 'delegate_agent', args: { agent: 'reviewer', task: 'x' } });
  assert.equal(legacy.name, 'delegate_agent');
  assert.equal(delegationTarget(legacy.name, legacy.args), 'reviewer');
  const plain = normalizeDelegation({ name: 'bash', args: { command: 'ls' } });
  assert.deepEqual(plain, { name: 'bash', args: { command: 'ls' } });
  const read = normalizeDelegation({ name: 'bash', args: { command: `karta delegate read ${CHILD} --offset 4096` } as Record<string, unknown> });
  assert.equal(read.name, 'delegate_read');
  assert.deepEqual(read.args, { id: CHILD });
  const quoted = normalizeDelegation({ name: 'bash', args: { command: "karta delegate run --agent 'my agent' -- x" } as Record<string, unknown> });
  assert.equal(quoted.args.agent, 'my agent');
  // the retired engines' shapes still start a delegation; the seam's acting verbs never do
  assert.equal(isDelegationLaunch('delegate_research-agent'), true);
  assert.equal(isDelegationLaunch('delegate_agent'), true);
  assert.equal(isDelegationLaunch('delegate_wait'), false);
  assert.equal(isDelegationTool('delegate_wait'), true);
  assert.equal(delegationTarget('delegate_research-agent', {}), 'research-agent');
  assert.equal(delegationTarget('delegate_wait', { id: 'x' }), '');
});

test('the slideout group: a refused launch is done at once with its refusal; a wait without its call row binds by the result', () => {
  const refused = delegationGroups([
    { id: 'a1', role: 'assistant', content: '', tool_calls: bash('c1', 'karta delegate run --agent nobody -- x'), agent: '', execution_id: 'exec-root-s', seq: 1 },
    { id: 't1', role: 'tool', tool_call_id: 'c1', tool_name: 'delegate_run', content: '[not_offered] no agent "nobody"', agent: '', execution_id: 'exec-root-s', seq: 2 },
  ] as never);
  assert.equal(refused.length, 1);
  assert.equal(refused[0].done, true, 'a refusal never shows as working');
  assert.match(refused[0].report, /no agent/);
  // a wait whose call row is not in the page (a script's, or a later page): the result names the child
  const bridged = delegationGroups([
    rows[1],
    { id: 'tw', role: 'tool', tool_call_id: 'script:3', tool_name: 'delegate_wait', content: `${CHILD} reviewer completed — its answer:\nthe review: three flaws`, agent: '', execution_id: 'exec-root-s', seq: 3 },
  ] as never);
  assert.equal(bridged.length, 1);
  assert.equal(bridged[0].executionId, CHILD);
  assert.equal(bridged[0].done, true);
});

test('the slideout group: the launch binds the child by id, the child\'s rows and answer join it, wait closes it', () => {
  const groups = delegationGroups(rows as never);
  assert.equal(groups.length, 1);
  const [g] = groups;
  assert.equal(g.agent, 'reviewer');
  assert.equal(g.task, 'review the plan');
  assert.equal(g.executionId, CHILD, 'the launch acknowledgement binds the child execution');
  assert.ok(g.rows.length >= 2, "the child's rows join the group");
  assert.ok(g.rows.every((r) => r.execution_id === CHILD));
  assert.equal(g.done, true);
  assert.match(g.report, /the review: three flaws/);
});

const CHILD_B = 'exec-child-reviewer-1797025-2';
const twoLaunches = [
  { id: 'u1', role: 'user', content: 'two reviews', seq: 1 },
  { id: 'a1', role: 'assistant', content: '', tool_calls: bash('c1', 'karta delegate run --agent reviewer -- review A'), agent: '', execution_id: 'exec-root-s', seq: 2 },
  { id: 'a2', role: 'assistant', content: '', tool_calls: bash('c2', 'karta delegate run --agent reviewer -- review B'), agent: '', execution_id: 'exec-root-s', seq: 3 },
  { id: 't1', role: 'tool', tool_call_id: 'c1', tool_name: 'delegate_run', content: `started ${CHILD} (reviewer)`, agent: '', execution_id: 'exec-root-s', seq: 4 },
  // A's rows arrive while B's launch is still the open one: only the id tells them apart
  { id: 'k1', role: 'assistant', content: '', tool_calls: bash('a1', 'echo A'), agent: 'reviewer', execution_id: CHILD, seq: 5 },
  { id: 'ak1', role: 'tool', tool_call_id: 'a1', tool_name: 'shell', content: 'A', agent: 'reviewer', execution_id: CHILD, seq: 6 },
  { id: 't2', role: 'tool', tool_call_id: 'c2', tool_name: 'delegate_run', content: `started ${CHILD_B} (reviewer)`, agent: '', execution_id: 'exec-root-s', seq: 7 },
  { id: 'b1', role: 'assistant', content: '', tool_calls: bash('k1', 'echo B'), agent: 'reviewer', execution_id: CHILD_B, seq: 8 },
  { id: 'bk1', role: 'tool', tool_call_id: 'k1', tool_name: 'shell', content: 'B', agent: 'reviewer', execution_id: CHILD_B, seq: 9 },
];

test('two children of one agent nest under the launch that started each, by execution id', () => {
  const steps = buildSteps(twoLaunches as never);
  const launches = steps.filter((s) => s.tool === 'delegate_run');
  assert.equal(launches.length, 2, 'two launches, two steps');
  assert.deepEqual(launches.map((l) => l.children.map((c) => c.executionId)), [[CHILD], [CHILD_B]], 'each child under its own launch — by the id its launch was answered with');
});

const CHILD_C = 'exec-child-reviewer-1797025-3';
const oneResultMissing = [
  { id: 'a1', role: 'assistant', content: '', tool_calls: bash('c1', 'karta delegate run --agent reviewer -- review A'), agent: '', execution_id: 'exec-root-s', seq: 1 },
  { id: 'a2', role: 'assistant', content: '', tool_calls: bash('c2', 'karta delegate run --agent reviewer -- review C'), agent: '', execution_id: 'exec-root-s', seq: 2 },
  { id: 't2', role: 'tool', tool_call_id: 'c2', tool_name: 'delegate_run', content: `started ${CHILD_C} (reviewer)`, agent: '', execution_id: 'exec-root-s', seq: 3 },
  // A's launch result is not in this page: its child can only match by agent name — and must take the launch nobody owns
  { id: 'k1', role: 'assistant', content: '', tool_calls: bash('a1', 'echo A'), agent: 'reviewer', execution_id: CHILD, seq: 4 },
  { id: 'ak1', role: 'tool', tool_call_id: 'a1', tool_name: 'shell', content: 'A', agent: 'reviewer', execution_id: CHILD, seq: 5 },
  { id: 'c1', role: 'assistant', content: '', tool_calls: bash('c9', 'echo C'), agent: 'reviewer', execution_id: CHILD_C, seq: 6 },
];

test('a child matched by agent name never takes the launch another child owns by id', () => {
  const launches = buildSteps(oneResultMissing as never).filter((s) => s.tool === 'delegate_run');
  assert.deepEqual(launches.map((l) => l.children.map((c) => c.executionId)), [[CHILD], [CHILD_C]], 'A under its own (unanswered) launch, C under the launch that named it');
});

test('a child matched by name never takes the open launch another child owns by id', () => {
  // A's rows arrive while C's launch is still the open one (its result has not landed) — and C's launch already names C
  const launches = buildSteps([
    { id: 'a1', role: 'assistant', content: '', tool_calls: bash('c1', 'karta delegate run --agent reviewer -- review A'), agent: '', execution_id: 'exec-root-s', seq: 1 },
    { id: 'a2', role: 'assistant', content: '', tool_calls: bash('c2', 'karta delegate run --agent reviewer -- review C'), agent: '', execution_id: 'exec-root-s', seq: 2 },
    { id: 'k1', role: 'assistant', content: '', tool_calls: bash('a1', 'echo A'), agent: 'reviewer', execution_id: CHILD, seq: 3 },
    { id: 't2', role: 'tool', tool_call_id: 'c2', tool_name: 'delegate_run', content: `started ${CHILD_C} (reviewer)`, agent: '', execution_id: 'exec-root-s', seq: 4 },
  ] as never).filter((s) => s.tool === 'delegate_run');
  assert.deepEqual(launches.map((l) => l.children.map((c) => c.executionId)), [[CHILD], []], 'A under its own launch, never under the open one that names C');
});

test('the slideout group matches a child by its execution before an open launch to the same agent', () => {
  const groups = delegationGroups([
    { id: 'a1', role: 'assistant', content: '', tool_calls: bash('c1', 'karta delegate run --agent reviewer -- review A'), agent: '', execution_id: 'exec-root-s', seq: 1 },
    { id: 'a2', role: 'assistant', content: '', tool_calls: bash('c2', 'karta delegate run --agent reviewer -- review C'), agent: '', execution_id: 'exec-root-s', seq: 2 },
    { id: 't2', role: 'tool', tool_call_id: 'c2', tool_name: 'delegate_run', content: `started ${CHILD_C} (reviewer)`, agent: '', execution_id: 'exec-root-s', seq: 3 },
    { id: 'c1', role: 'assistant', content: '', tool_calls: bash('c9', 'echo C'), agent: 'reviewer', execution_id: CHILD_C, seq: 4 },
  ] as never);
  assert.equal(groups.length, 2);
  assert.deepEqual(groups.map((g) => [g.executionId, g.rows.length]), [['', 0], [CHILD_C, 1]], "C's row joins the launch that names it, not the earlier open one");
});

test('the transcript reads a delegation: the call that starts it, the child nested under it, the wait beside it', () => {
  const steps = buildSteps(rows as never);
  assert.equal(steps.length, 2, 'the delegation and the wait are steps; the answer is the chat');
  const [delegation, wait] = steps;
  assert.equal(delegation.tool, 'delegate_run');
  assert.equal(delegation.calls[0].args.agent, 'reviewer');
  assert.deepEqual(describeCall(delegation.calls[0]), { verb: 'Delegated', object: 'reviewer — review the plan' });
  assert.equal(delegation.children.length, 1, "the child's step nests under the delegation");
  assert.equal(delegation.children[0].agent, 'reviewer');
  assert.equal(delegation.children[0].executionId, CHILD);
  assert.equal(wait.tool, 'delegate_wait');
  assert.equal(describeCall(wait.calls[0]).verb, 'Waited for');
  assert.equal(parseCalls(rows[1] as never)[0].name, 'delegate_run');
});
