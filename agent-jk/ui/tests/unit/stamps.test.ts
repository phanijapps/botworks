import { test } from 'node:test';
import assert from 'node:assert/strict';
import { compareStamps, parseStamp, stampAfter, stampBefore } from '../../src/entities/timeline-event/stamps.ts';

test('stamps keep the daemon\'s nanosecond precision within a millisecond', () => {
  const a = parseStamp('2026-11-28T10:00:00.123456789Z')!;
  const b = parseStamp('2026-11-28T10:00:00.123000001Z')!;
  assert.equal(a.ms, b.ms); // the same millisecond — Date.parse could not tell them apart
  assert.equal(a.ns, 456789);
  assert.equal(b.ns, 1);
  assert.ok(stampBefore(b, a));
  assert.ok(stampAfter(a, b));
  assert.ok(!stampBefore(a, b));
  assert.equal(compareStamps(a, { ms: a.ms, ns: 456789 }), 0);
});

test('stamps handle every RFC3339 shape the daemon emits', () => {
  assert.deepEqual(parseStamp('2026-11-28T10:00:00Z'), { ms: Date.parse('2026-11-28T10:00:00Z'), ns: 0 });
  assert.deepEqual(parseStamp('2026-11-28T10:00:00.5Z'), { ms: Date.parse('2026-11-28T10:00:00.5Z'), ns: 0 });
  assert.deepEqual(parseStamp('2026-11-28T10:00:00.123Z'), { ms: Date.parse('2026-11-28T10:00:00.123Z'), ns: 0 });
  assert.deepEqual(parseStamp('2026-11-28T10:00:00.1234Z'), { ms: Date.parse('2026-11-28T10:00:00.123Z'), ns: 400000 });
  assert.deepEqual(parseStamp('2026-11-28T10:00:00.12345-05:00'), { ms: Date.parse('2026-11-28T10:00:00.12345-05:00'), ns: 450000 });
  assert.equal(parseStamp('not a date'), null);
  assert.equal(parseStamp(undefined), null);
});

test('ordering across milliseconds is by time first', () => {
  const earlier = parseStamp('2026-11-28T10:00:00.999999999Z')!;
  const later = parseStamp('2026-11-28T10:00:01.000000001Z')!;
  assert.ok(stampBefore(earlier, later));
});
