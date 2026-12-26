// S2b — what choosing a skill does with the draft, and when a picked draft
// may be sent: the decision table, one assertion per row
// (docs/architecture/design/skills-decision-model-s2b.md).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applySkillPick, pickedSendBlock, pickRequest } from '../../src/features/chat-stream/composer-pick.ts';
import type { Skill } from '../../src/shared/api/client';
import type { SendBlockInput } from '../../src/features/chat-stream/composer-pick.ts';

const skill = { name: 'pdf', description: 'Work with PDFs', directory: '/s/pdf', origin: 'local', content_hash: 'abc123' } as Skill;
const unreadable = { name: 'pdf', description: 'Work with PDFs', directory: '/s/pdf', origin: 'local' } as Skill;
const plain: SendBlockInput = { pick: { name: 'pdf', hash: 'abc123' }, isResearch: false, text: 'summarise this', files: 0, updating: false, dollarCommand: false, forced: false };

test('the "/" key: a pick consumes only the query, keeping leading whitespace', () => {
  const a = applySkillPick({ isResearch: false, query: 'pd', draft: '  /pd', skill });
  assert.deepEqual(a, { kind: 'pick', pick: { name: 'pdf', hash: 'abc123' }, draft: '  ', announcement: 'pdf picked for this message.' });
  const bare = applySkillPick({ isResearch: false, query: '', draft: '/', skill });
  assert.equal(bare.kind === 'pick' ? bare.draft : 'not a pick', '');
});

test('the Skill button: a pick keeps every character of the prose', () => {
  const draft = 'Please   \n review this for me';
  const kept = applySkillPick({ isResearch: false, query: null, draft, skill });
  assert.equal(kept.kind === 'pick' ? kept.draft : 'not a pick', draft);
});

test('an agent chat types the sentence: a lone query consumed, other prose kept', () => {
  assert.deepEqual(applySkillPick({ isResearch: true, query: '', draft: '/', skill }), { kind: 'type', draft: 'Use the pdf skill. ' });
  assert.deepEqual(applySkillPick({ isResearch: true, query: null, draft: 'review this  ', skill }), { kind: 'type', draft: 'review this\nUse the pdf skill. ' });
});

test('a leading $agent command types the sentence, even in Quick Chat', () => {
  assert.equal(applySkillPick({ isResearch: false, query: null, draft: '$researcher find it ', skill }).kind, 'type');
});

test('a skill whose file the picker could not read is refused, never sent without its hash', () => {
  const refused = applySkillPick({ isResearch: false, query: '', draft: '/', skill: unreadable });
  assert.equal(refused.kind, 'refuse');
  assert.match(refused.kind === 'refuse' ? refused.reason : 'not a refusal', /couldn't be read/);
});

test('a plain Quick Chat message with a pick goes; nothing without a pick is ever blocked', () => {
  assert.equal(pickedSendBlock(plain), '');
  assert.equal(pickedSendBlock({ ...plain, pick: null, files: 2, isResearch: true }), '');
});

test('each route that would drop the pick is blocked, asking for removal', () => {
  const remove = /Remove the picked skill/;
  assert.match(pickedSendBlock({ ...plain, isResearch: true }), remove);
  assert.match(pickedSendBlock({ ...plain, dollarCommand: true }), remove);
  assert.match(pickedSendBlock({ ...plain, updating: true }), remove);
  assert.match(pickedSendBlock({ ...plain, files: 1 }), remove);
  assert.match(pickedSendBlock({ ...plain, forced: true }), remove);
});

test('a blank message keeps the chip and asks for text', () => {
  assert.equal(pickedSendBlock({ ...plain, text: '   ' }), 'Type a message for the picked skill.');
});

test('the request carries the name and the shown hash; nothing without a pick; no empty hash', () => {
  assert.deepEqual(pickRequest({ name: 'pdf', hash: 'abc123' }), { skill: 'pdf', skill_hash: 'abc123' });
  assert.deepEqual(pickRequest({ name: 'pdf' }), { skill: 'pdf' });
  assert.equal(pickRequest(null), undefined);
});
