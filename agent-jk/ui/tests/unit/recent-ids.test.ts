import { test } from 'node:test';
import assert from 'node:assert/strict';
import { RecentIds } from '../../src/shared/sse/recent-ids.ts';

test('a new id is added once; a repeat is reported as seen', () => {
  const seen = new RecentIds(3);
  assert.equal(seen.add('a'), true);
  assert.equal(seen.add('a'), false);
  assert.equal(seen.has('a'), true);
  assert.equal(seen.has('b'), false);
  assert.equal(seen.size, 1);
});

test('the set keeps only the most recent ids and forgets the oldest first', () => {
  const seen = new RecentIds(3);
  for (const id of ['a', 'b', 'c', 'd']) seen.add(id);
  assert.equal(seen.size, 3);
  assert.equal(seen.has('a'), false);
  for (const id of ['b', 'c', 'd']) assert.equal(seen.has(id), true);
  // Re-adding a retained id stays deduped and keeps its place; adding a
  // new one evicts the OLDEST retained id ('b'), not the one just touched.
  assert.equal(seen.add('b'), false);
  assert.equal(seen.add('a'), true);
  assert.equal(seen.size, 3);
  assert.equal(seen.has('b'), false);
  assert.equal(seen.has('c'), true);
  assert.equal(seen.has('d'), true);
  assert.equal(seen.has('a'), true);
});

test('clear empties the set; the cap must be positive', () => {
  const seen = new RecentIds(1000);
  seen.add('x');
  seen.clear();
  assert.equal(seen.size, 0);
  assert.throws(() => new RecentIds(0));
});

test('the timeline cap (1000) bounds memory over a long session', () => {
  const seen = new RecentIds(1000);
  for (let i = 0; i < 5000; i++) seen.add(`ev-${i}`);
  assert.equal(seen.size, 1000);
  assert.equal(seen.has('ev-3999'), false);
  assert.equal(seen.has('ev-4000'), true);
});
