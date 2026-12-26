// Unit tests for the live-activity reducer: the model's narration and the
// tool calls arrive as frames before any row persists; engine bookkeeping
// lines stay out; a terminal frame closes the live view. node:test, no DOM.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { deriveLive, emptyLive, liveLinePreview, liveToolVerb, reduceLive, type LiveActivity } from '../../src/features/chat-stream/live-activity.ts';

const step = (id: string, text: string, executionId = 'exec-a') => ({ id, kind: 'agent_step', text, executionId, receivedAt: 1 });
const tool = (id: string, name: string, executionId = 'exec-a') => ({ id, kind: 'tool_call', tool: name, executionId, receivedAt: 2 });

test('narration lines accumulate newest-last and engine lines are ignored', () => {
  let s: LiveActivity = emptyLive();
  s = reduceLive(s, step('e1', 'engine: thinking · context 24068 est · budget 984576'));
  assert.equal(s.lines.length, 0, 'the context line is bookkeeping, not narration');
  s = reduceLive(s, step('e2', "I'll run this as a multi-step fact-check in the existing ward."));
  s = reduceLive(s, step('e3', 'Ward active, dated 2026-12-01. Let me check the ward state.'));
  s = reduceLive(s, step('e4', 'hook PreToolUse shell: allow'));
  assert.deepEqual(s.lines.map((l) => l.text), ["I'll run this as a multi-step fact-check in the existing ward.", 'Ward active, dated 2026-12-01. Let me check the ward state.']);
  assert.equal(s.executionId, 'exec-a');
});

test('narration is bounded to the last few lines', () => {
  let s = emptyLive();
  for (let i = 0; i < 10; i++) s = reduceLive(s, step(`e${i}`, `line ${i}`));
  assert.equal(s.lines.length, 4);
  assert.equal(s.lines[0].text, 'line 6');
  assert.equal(s.lines[3].text, 'line 9');
});

test('a repeated frame id replaces rather than duplicates its line', () => {
  let s = reduceLive(emptyLive(), step('e1', 'first'));
  s = reduceLive(s, step('e1', 'first (replayed)'));
  assert.equal(s.lines.length, 1);
  assert.equal(s.lines[0].text, 'first (replayed)');
});

test('tool_call frames become done chips in arrival order, bounded', () => {
  let s = emptyLive();
  for (let i = 0; i < 10; i++) s = reduceLive(s, tool(`t${i}`, i % 2 ? 'read' : 'shell'));
  assert.equal(s.tools.length, 8);
  assert.equal(s.tools[0].id, 't2');
  assert.ok(s.tools.every((t) => t.done), 'a published tool_call frame is a completed call');
  assert.equal(s.lines.length, 0, 'tool frames do not touch narration');
});

test('a terminal session frame for the live execution closes the live view', () => {
  let s = reduceLive(emptyLive(), step('e1', 'working'));
  s = reduceLive(s, tool('t1', 'shell'));
  s = reduceLive(s, { id: 's1', kind: 'session', text: 'run completed', executionId: 'exec-a', receivedAt: 3 });
  assert.equal(s.executionId, '');
  assert.ok(s.tools.every((t) => t.done));
  // A terminal frame for ANOTHER execution does not close ours.
  s = reduceLive(emptyLive(), step('e1', 'working', 'exec-a'));
  s = reduceLive(s, { id: 's2', kind: 'session', text: 'run completed', executionId: 'exec-zzz', receivedAt: 3 });
  assert.equal(s.executionId, 'exec-a');
});

test('deriveLive folds a replayed run and ignores unrelated kinds', () => {
  const s = deriveLive([
    step('e1', 'plan'),
    { id: 'h1', kind: 'hook_decision', executionId: 'exec-a' },
    tool('t1', 'shell'),
    step('e2', 'engine: reclaim 2600 -> 1071 est'),
    { id: 'd1', kind: 'delegation_started', executionId: 'exec-a' },
  ]);
  assert.deepEqual(s.lines.map((l) => l.text), ['plan']);
  assert.equal(s.tools.length, 1);
});

test('liveToolVerb names the common tools and NEVER embeds the tool name', () => {
  // The card renders "verb · name": a verb that carried the name read as
  // "Called ward_list ward_list" (2026-12-02).
  for (const name of ['shell', 'read', 'karta_read_delegation', 'write', 'delegate_research-agent', 'mcp_brave-mcp_brave_web_search', 'karta_post', 'ward_use', 'ward_list']) {
    const verb = liveToolVerb(name);
    assert.ok(!verb.includes(name), `"${verb}" must not repeat the tool name "${name}"`);
  }
  assert.equal(liveToolVerb('shell'), 'Ran');
  assert.equal(liveToolVerb('read'), 'Read');
  assert.equal(liveToolVerb('karta_read_delegation'), 'Read');
  assert.equal(liveToolVerb('write'), 'Wrote');
  assert.equal(liveToolVerb('delegate_research-agent'), 'Delegated');
  assert.equal(liveToolVerb('mcp_brave-mcp_brave_web_search'), 'Searched');
  assert.equal(liveToolVerb('karta_post'), 'Called');
  assert.equal(liveToolVerb('ward_use'), 'Called');
});

test('liveLinePreview keeps a short line whole and cuts a long one at a sentence', () => {
  assert.equal(liveLinePreview('short line'), 'short line');
  const long = 'x'.repeat(100) + '. ' + 'y'.repeat(300);
  const p = liveLinePreview(long, 220);
  assert.ok(p.length <= 221);
  assert.ok(p.endsWith('…'));
  assert.ok(p.startsWith('x'.repeat(100) + '.'), 'cut lands after the first sentence');
  const noSentence = 'z'.repeat(500);
  assert.equal(liveLinePreview(noSentence, 220), 'z'.repeat(220) + '…');
});

test('a trailing frame after the terminal (the SessionEnd hook) never resurrects the run as live', () => {
  // The real stream of a finished session ends: … agent_step, session "run
  // completed", hook_decision "SessionEnd" — and a page load replays all of
  // it. The last frame carries the execution id; the Work panel read the
  // session as "live" forever (2026-12-02).
  const exec = 'exec-root-s1';
  let a = emptyLive();
  a = reduceLive(a, { id: 'e1', kind: 'agent_step', text: 'Looking at the claim.', executionId: exec, receivedAt: 1 });
  assert.equal(a.executionId, exec);
  a = reduceLive(a, { id: 'e2', kind: 'tool_call', tool: 'shell', executionId: exec, receivedAt: 2 });
  assert.equal(a.executionId, exec);
  a = reduceLive(a, { id: 'e3', kind: 'session', text: 'run completed', executionId: exec, receivedAt: 3 });
  assert.equal(a.executionId, '', 'the terminal closes the run');
  a = reduceLive(a, { id: 'e4', kind: 'hook_decision', text: 'hook SessionEnd: allow', executionId: exec, receivedAt: 4 });
  assert.equal(a.executionId, '', 'a trailing hook frame must NOT re-open it');
  assert.equal(a.thinking, false);
  // And the heartbeat alone (no narration yet) does mark a FRESH run live:
  let b = reduceLive(emptyLive(), { id: 'f1', kind: 'agent_step', text: 'engine: thinking · context 1 est · budget 2', executionId: 'exec-root-s2', receivedAt: 5 });
  assert.equal(b.executionId, 'exec-root-s2');
  assert.equal(b.thinking, true, 'engine lines are the heartbeat while nothing is narrated');
  assert.ok(b.lastFrameAt >= 5);
});
