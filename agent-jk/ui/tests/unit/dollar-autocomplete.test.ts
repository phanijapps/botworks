import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applyDollarChoice, matchDollarPrefix, parseLeadingDollarAgent } from '../../src/features/chat-stream/dollar-autocomplete.ts';

const roster = [
  { type: 'ward' as const, name: 'coder', display_name: 'Go Coder', folder: '/work/app' },
  { type: 'ward' as const, name: 'researcher', display_name: 'Deep Researcher', ward: 'markets' },
];

test('matchDollarPrefix triggers on bare $ and filters by name or display name', () => {
  assert.equal(matchDollarPrefix('$', roster)?.items.length, 2);
  assert.deepEqual(matchDollarPrefix('$cod', roster)?.items.map((a) => a.name), ['coder']);
  assert.deepEqual(matchDollarPrefix('$deep', roster)?.items.map((a) => a.name), ['researcher']);
});

test('matchDollarPrefix ignores currency, plain text, and completed commands', () => {
  assert.equal(matchDollarPrefix('$100', roster), null);
  assert.equal(matchDollarPrefix('hello $coder', roster), null);
  assert.equal(matchDollarPrefix('$coder fix tests', roster), null);
});

test('parseLeadingDollarAgent and applyDollarChoice round-trip cleanly', () => {
  assert.equal(applyDollarChoice('coder'), '$coder ');
  assert.deepEqual(parseLeadingDollarAgent('$coder check pwd'), { name: 'coder', prompt: 'check pwd' });
  assert.equal(parseLeadingDollarAgent('$100 budget'), null);
});
