import { test } from 'node:test';
import assert from 'node:assert/strict';
import { buildAgentPayload, emptyAgentForm, formFromDetail } from '../../src/features/agents/agent-form-rules.ts';

test('buildAgentPayload enforces managed name and tri-state tools/mcps', () => {
  const f = emptyAgentForm();
  f.name = '100-bad';
  assert.ok(buildAgentPayload(f, true).error);

  f.name = 'coder';
  assert.match(buildAgentPayload(f, true).error ?? '', /Choose a ward/);
  f.ward = 'release';
  f.wardDefault = true;
  f.toolsMode = 'none';
  f.mcpsMode = 'custom';
  f.mcpsCSV = 'github, docs';
  f.maxSteps = 32;
  f.systemPrompt = 'Write Go.';
  const res = buildAgentPayload(f, true);
  assert.equal(res.error, undefined);
  assert.deepEqual(res.create?.tools, []);
  assert.deepEqual(res.create?.mcps, ['github', 'docs']);
  assert.equal(res.create?.type, 'ward');
  assert.equal(res.create?.ward, 'release');
  assert.equal(res.create?.ward_default, true);
});

test('numeric fields take a number or null (Svelte 5 coerces type=number inputs), and reject out-of-range', () => {
  const f = emptyAgentForm();
  f.name = 'coder';
  f.ward = 'release';
  f.maxSteps = 40;
  f.maxParallel = null; // cleared by the user
  f.memoryRecallLimit = 8;
  const ok = buildAgentPayload(f, true);
  assert.equal(ok.error, undefined);
  assert.equal(ok.create?.max_steps, 40);
  assert.equal(ok.create?.max_parallel, undefined); // null = unset, not sent
  f.maxSteps = 500;
  assert.match(String(buildAgentPayload(f, true).error), /Max steps must be an integer between 0 and 96/);
});

test('formFromDetail round-trips none vs all allowlists cleanly', () => {
  const st = formFromDetail({
    name: 'quiet',
    type: 'ward',
    ward: 'release',
    system_prompt: 'Hi',
    skills: false,
    memory_recall: true,
    memory_recall_limit: 4,
    tools: [],
  });
  assert.equal(st.toolsMode, 'none');
  assert.equal(st.mcpsMode, 'all');
  const up = buildAgentPayload(st, false);
  assert.deepEqual(up.update?.tools, []);
  assert.equal(up.update?.mcps, undefined);
});
