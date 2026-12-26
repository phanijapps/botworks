// Unit tests for the context-meter derivation: the engine's two line
// shapes parse, the per-execution map folds a full run, and nothing is
// inferred beyond what the engine emitted. node:test, no DOM.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  applyContextEvent, contextFraction, deriveContextUsage, endThinking, fmtTokensShort, parseContextLine,
} from '../../src/features/chat-stream/context-meter.ts';

const step = (text: string, executionId?: string, agent?: string) => ({ kind: 'agent_step', text, executionId, agent });

test('parseContextLine reads the thinking line with and without a budget', () => {
  assert.deepEqual(parseContextLine('engine: thinking · context 82912 est · budget 984576'), { context: 82912, budget: 984576, thinking: true });
  assert.deepEqual(parseContextLine('engine: thinking · context 4310 est'), { context: 4310, budget: undefined, thinking: true });
});

test('parseContextLine reads the reclaim line as before → after', () => {
  assert.deepEqual(parseContextLine('engine: reclaim 2597 -> 1071 est (target 1950, limit 2600)'), { context: 1071, beforeReclaim: 2597 });
});

test('parseContextLine ignores every other engine line', () => {
  for (const t of [
    'engine: reclaim skipped: compaction: nothing older than the kept tail',
    'engine: reclaim candidate 3000 still over limit 2600; history left unchanged (2597 -> 3000 est)',
    'engine: thinking about it', // near-miss: must not match
    'engine: reclaim blocked by a PreCompact hook — no',
    '',
  ]) assert.equal(parseContextLine(t), null, t);
});

test('applyContextEvent folds per execution and keeps the last budget seen', () => {
  const m = new Map();
  applyContextEvent(m, step('engine: thinking · context 1000 est · budget 5000', 'exec-a', 'root'));
  applyContextEvent(m, step('engine: thinking · context 2000 est', 'exec-a', 'root')); // budget omitted → kept
  assert.equal(m.get('exec-a')?.budget, 5000);
  assert.equal(m.get('exec-a')?.context, 2000);
  assert.equal(m.get('exec-a')?.thinking, true);
  applyContextEvent(m, step('engine: reclaim 2000 -> 900 est (target 3750, limit 5000)', 'exec-a', 'root'));
  assert.deepEqual(m.get('exec-a'), { context: 900, budget: 5000, beforeReclaim: 2000, thinking: true });
  // A different execution is a separate row.
  applyContextEvent(m, step('engine: thinking · context 300 est · budget 2000', 'exec-b', 'research-agent'));
  assert.equal(m.get('exec-b')?.context, 300);
  assert.equal(m.get('exec-a')?.context, 900);
});

test('endThinking ends the phase on a tool row and on completion, not on other steps', () => {
  const m = new Map();
  applyContextEvent(m, step('engine: thinking · context 100 est · budget 1000', 'exec-a'));
  endThinking(m, { kind: 'agent_step', executionId: 'exec-a' });
  assert.equal(m.get('exec-a')?.thinking, true, 'an agent_step is not the end of thinking');
  endThinking(m, { kind: 'tool_call', executionId: 'exec-a' });
  assert.equal(m.get('exec-a')?.thinking, false);
  applyContextEvent(m, step('engine: thinking · context 150 est · budget 1000', 'exec-a'));
  endThinking(m, { kind: 'delegation_completed', executionId: 'exec-a' });
  assert.equal(m.get('exec-a')?.thinking, false);
});

test('deriveContextUsage replays a two-child run into independent rows', () => {
  const events = [
    step('engine: thinking · context 11000 est · budget 984576', 'exec-root', 'root'),
    { kind: 'tool_call', executionId: 'exec-root', agent: 'root' },
    step('engine: thinking · context 12000 est · budget 984576', 'exec-c1', 'research-agent'),
    { kind: 'tool_call', executionId: 'exec-c1', agent: 'research-agent' },
    step('engine: thinking · context 30000 est · budget 984576', 'exec-c1', 'research-agent'),
    { kind: 'tool_call', executionId: 'exec-c1', agent: 'research-agent' },
    // Wire shape (snake_case) must land in the same keyed row as the store shape.
    { kind: 'agent_step', text: 'engine: thinking · context 70000 est · budget 984576', execution_id: 'exec-c2', agent: 'research-agent' },
    step('engine: reclaim 2600 -> 1071 est (target 1950, limit 2600)', 'exec-c2', 'research-agent'),
  ];
  const m = deriveContextUsage(events);
  assert.equal(m.size, 3);
  assert.equal(m.get('exec-root')?.thinking, false);
  assert.equal(m.get('exec-c1')?.context, 30000);
  assert.equal(m.get('exec-c2')?.context, 1071);
  assert.equal(m.get('exec-c2')?.beforeReclaim, 2600);
  assert.equal(m.get('exec-c2')?.thinking, true, 'still thinking: no tool row yet');
});

test('contextFraction is a clamped ratio and undefined without a budget', () => {
  assert.equal(contextFraction({ context: 500, budget: 1000, thinking: true }), 0.5);
  assert.equal(contextFraction({ context: 2500, budget: 1000, thinking: true }), 1);
  assert.equal(contextFraction({ context: 500, thinking: true }), undefined);
  assert.equal(contextFraction(undefined), undefined);
  assert.equal(contextFraction({ context: 0, budget: 1000, thinking: true }), undefined);
});

test('fmtTokensShort compacts to K and M', () => {
  assert.equal(fmtTokensShort(900), '900');
  assert.equal(fmtTokensShort(64000), '64K');
  assert.equal(fmtTokensShort(82912), '83K');
  assert.equal(fmtTokensShort(984576), '985K');
  assert.equal(fmtTokensShort(1048576), '1.0M');
});

test('execution_id (wire) and executionId (store) are the same key', () => {
  const m = new Map();
  applyContextEvent(m, { kind: 'agent_step', text: 'engine: thinking · context 100 est · budget 1000', execution_id: 'exec-x', agent: 'root' });
  applyContextEvent(m, { kind: 'agent_step', text: 'engine: reclaim 100 -> 50 est (target 750, limit 1000)', executionId: 'exec-x', agent: 'root' });
  assert.equal(m.size, 1);
  assert.deepEqual(m.get('exec-x'), { context: 50, budget: 1000, beforeReclaim: 100, thinking: true });
});
