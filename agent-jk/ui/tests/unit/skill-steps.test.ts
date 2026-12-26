import { test } from 'node:test';
import assert from 'node:assert/strict';
import type { ChatMessage } from '../../src/shared/api/client.ts';
import {
  buildSteps,
  describeCall,
  isSkillRefusal,
  isSkillStep,
  skillCall,
  skillRowCount,
  stepHint,
  type Step,
  type ToolCall,
} from '../../src/features/chat-stream/steps.ts';

// Skills in the Log (U1): a skill command is named by what it did — searched,
// loaded, read — and never merged into the shell's "3 calls"; what the
// person's row remembers leads the Log as its own rows, the pick marked "by
// you" and the offer "not used" only when none of its skills was loaded. A
// refused load comes back as `[<code>] skill_load: …`, which the generic error
// test does not read, so it is judged here by its own shape.

type Row = Partial<ChatMessage> & { id: string; role: string; seq: number };
const rows = (r: Row[]) => r as unknown as ChatMessage[];
const bash = (id: string, command: string) =>
  JSON.stringify([{ id, type: 'function', function: { name: 'bash', arguments: JSON.stringify({ command, description: 'test' }) } }]);
const call = (id: string, command: string): ToolCall => ({ id, name: 'bash', args: { command } });
const intent = (id: string, command: string, seq: number): Row => ({ id, role: 'assistant', content: '', tool_calls: bash(id, command), agent: '', execution_id: 'exec-1', seq });
const result = (id: string, content: string, seq: number): Row => ({ id: `t-${id}`, role: 'tool', tool_call_id: id, tool_name: 'bash', content, agent: '', execution_id: 'exec-1', seq });

const LOADED = 'Skill: archify\nSource: shared\nFolder: /skills/archify/\n\n---\nname: archify\n---\nthe instructions';
const REFUSED = '[not_available] skill_load: "archify" is about 90,000 tokens and this request has about 12,000 free of the model\'s context window, so it is not returned.';

test('a skill command is named by the act it carried, whatever shell tool delivered it', () => {
  assert.deepEqual(describeCall(call('c', 'karta skill search release diagram')), { verb: 'Searched skills', object: 'release diagram' });
  assert.deepEqual(describeCall(call('c', 'karta skill load archify')), { verb: 'Loaded skill', object: 'archify' });
  assert.deepEqual(describeCall(call('c', 'karta skill read archify references/recipes.md')), { verb: 'Read', object: 'archify/references/recipes.md' });
  assert.deepEqual(describeCall(call('c', 'karta skill list')), { verb: 'Listed skills', object: '' });
  assert.deepEqual(describeCall(call('c', 'ls -la')), { verb: 'Called', object: 'bash' }, 'a plain command keeps the shell\'s own name');
  assert.equal(skillCall(call('c', 'cd /skills/archify && node bin/archify.mjs')), null, 'a script run is a command, not a skill verb');
});

test('a refused load is an attempt, never a load — read by the result\'s own shape, which the generic error test misses', () => {
  assert.equal(isSkillRefusal(REFUSED), true);
  assert.equal(isSkillRefusal(LOADED), false);
  assert.equal(/^(error|shell:|read:|write:)/i.test(REFUSED), false, 'the generic test would have called this a success');
  assert.deepEqual(describeCall(call('c', 'karta skill load archify'), { callId: 'c', output: REFUSED, isError: false }), { verb: 'Could not load skill', object: 'archify' });
  assert.deepEqual(describeCall(call('c', 'karta skill load archify'), { callId: 'c', output: LOADED, isError: false }), { verb: 'Loaded skill', object: 'archify' });
  assert.deepEqual(describeCall(call('c', 'karta skill read archify references/none.md'), { callId: 'c', output: '[invalid_input] skill_read: "references/none.md" is not in this skill. You have not read it; do not proceed as if you had.', isError: false }), { verb: 'Could not read', object: 'archify/references/none.md' });
  assert.deepEqual(describeCall(call('c', 'karta skill load archify'), { callId: 'c', output: 'error: tool failed', isError: true }), { verb: 'Could not load skill', object: 'archify' });
  // a call still pending is described by its act
  assert.deepEqual(describeCall(call('c', 'karta skill load archify')), { verb: 'Loaded skill', object: 'archify' });
});

test('the person\'s row leads the Log: the pick by you, the offer not used when none of it was loaded; skill calls never merge', () => {
  const steps = buildSteps(rows([
    { id: 'u1', role: 'user', content: 'make a diagram', seq: 1, skills: { picked: 'archify', offered: ['company-research', 'sec-filings'], tier: 1 } } as Row,
    intent('a', 'karta skill search release diagram', 2), result('a', '2 skills', 3),
    intent('b', 'karta skill load archify', 4), result('b', LOADED, 5),
    intent('c', 'karta skill read archify references/recipes.md', 6), result('c', 'the recipe', 7),
  ]));
  assert.equal(steps.length, 5, 'two remembered rows, three call rows — the three shell calls did not merge');
  assert.deepEqual(steps.map((s) => s.key), ['u1:pick', 'u1:offer', 'a', 'b', 'c']);
  assert.equal(steps[0].skill?.kind, 'pick');
  assert.equal(steps[0].skill?.name, 'archify');
  assert.equal(steps[1].skill?.kind, 'offer');
  assert.deepEqual(steps[1].skill?.names, ['company-research', 'sec-filings']);
  assert.equal(steps[1].skill?.notUsed, true, 'archify was loaded, but it was not among the offered');
  assert.deepEqual(steps.map(stepHint), ['by you', 'not used', 'ok', 'ok', 'ok']);
  for (const s of steps) assert.equal(isSkillStep(s), true, `${s.key} is a skill row`);
  assert.deepEqual(describeCall(steps[2].calls[0]), { verb: 'Searched skills', object: 'release diagram' });
  assert.deepEqual(describeCall(steps[3].calls[0]), { verb: 'Loaded skill', object: 'archify' });
  assert.deepEqual(describeCall(steps[4].calls[0]), { verb: 'Read', object: 'archify/references/recipes.md' });
  // the call rows keep their detail: the raw command and its result
  assert.equal(steps[3].outcomes[0].output, LOADED);
});

test('"not used" yields to the load: an offered skill the model then loaded is used', () => {
  const base: Row[] = [
    { id: 'u1', role: 'user', content: 'research acme', seq: 1, skills: { offered: ['company-research', 'sec-filings'], tier: 2 } } as Row,
  ];
  const offered = buildSteps(rows(base));
  assert.equal(offered.length, 1);
  assert.equal(offered[0].skill?.notUsed, true);
  assert.equal(stepHint(offered[0]), 'decision model · not used', 'the tier names who offered');
  const used = buildSteps(rows([...base, intent('b', 'karta skill load sec-filings', 2), result('b', LOADED, 3)]));
  assert.equal(used[0].skill?.notUsed, false);
  assert.equal(stepHint(used[0]), 'decision model');
  // a refused load of an offered skill is still "not used"
  const refused = buildSteps(rows([...base, intent('b', 'karta skill load sec-filings', 2), result('b', REFUSED, 3)]));
  assert.equal(refused[0].skill?.notUsed, true);
  assert.equal(stepHint(refused[1]), 'refused');
});

test('a refused load keeps its refusal beside it; a partial refusal counts', () => {
  const one = buildSteps(rows([intent('a', 'karta skill load archify', 1), result('a', REFUSED, 2)]));
  assert.equal(stepHint(one[0]), 'refused');
  assert.equal(describeCall(one[0].calls[0], one[0].outcomes[0]).verb, 'Could not load skill');
  const pending = buildSteps(rows([intent('a', 'karta skill load archify', 1)]));
  assert.equal(stepHint(pending[0]), '', 'a call with no result yet has no hint');
});

test('a row that remembers nothing adds nothing; a pick alone is one row', () => {
  const plain = buildSteps(rows([
    { id: 'u1', role: 'user', content: 'what is 2+2', seq: 1 } as Row,
    intent('a', 'echo 4', 2), result('a', '4', 3),
  ]));
  assert.equal(plain.length, 1);
  assert.equal(isSkillStep(plain[0]), false);
  assert.equal(stepHint(plain[0]), 'ok');
  assert.equal(skillRowCount({ skills: undefined } as unknown as ChatMessage), 0);
  assert.equal(skillRowCount(null), 0);
  assert.equal(skillRowCount({ skills: {} } as unknown as ChatMessage), 0);

  const picked = buildSteps(rows([{ id: 'u1', role: 'user', content: 'go', seq: 1, skills: { picked: 'archify' } } as Row]));
  assert.equal(picked.length, 1, 'a pick with no model call is still a row');
  assert.equal(picked[0].calls.length, 0, 'and no call behind it');
  assert.equal(skillRowCount({ skills: { picked: 'archify' } } as unknown as ChatMessage), 1);
  assert.equal(skillRowCount({ skills: { offered: ['a'] } } as unknown as ChatMessage), 1);
  assert.equal(skillRowCount({ skills: { picked: 'x', offered: ['a', 'b'] } } as unknown as ChatMessage), 2);
});

test('three plain shell calls still merge into one row — only skill commands are exempt', () => {
  const merged = buildSteps(rows([
    intent('a', 'echo 1', 1), result('a', '1', 2),
    intent('b', 'echo 2', 3), result('b', '2', 4),
    intent('c', 'echo 3', 5), result('c', '3', 6),
  ]));
  assert.equal(merged.length, 1);
  assert.equal(merged[0].merged, 3);
});
