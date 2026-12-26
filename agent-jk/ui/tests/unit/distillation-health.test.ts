// Unit tests for the distillation health card's pure rules (knowledge-graph
// A4): the badge's precedence, the tally, recoverability, the retry label,
// reasons, the re-queue outcome line and the short id / relative time.
// node:test.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { badge, formatWhen, gone, lastPassLine, reasonFor, recoverable, retryLabel, retryOutcome, shortId, tally, type DistillationStatus } from '../../src/features/settings/advanced/distillation-health.ts';

const NOW = Date.parse('2026-12-20T13:00:00Z');

function dead(over: Partial<DistillationStatus['dead_sessions'][number]> = {}): DistillationStatus['dead_sessions'][number] {
  return { session_id: 'research-1800000000000000123-1', attempts: 3, at: '2026-12-19T20:07:38Z', session_gone: false, ...over };
}

function status(over: Partial<DistillationStatus> = {}): DistillationStatus {
  return { ok: 43, dead: 2, retry: 1, dead_sessions: [dead(), dead({ session_id: 'goal-1', session_gone: true })], ...over };
}

test('the badge: dead letters win over retrying, which wins over healthy; unknown before the first read', () => {
  assert.deepEqual(badge(null, ''), { label: 'unknown', tone: '' });
  assert.deepEqual(badge(status(), ''), { label: '2 dead-lettered', tone: 'warn' });
  assert.deepEqual(badge(status({ dead: 0, dead_sessions: [] }), ''), { label: 'retrying', tone: '' });
  assert.deepEqual(badge(status({ dead: 0, dead_sessions: [], retry: 0 }), ''), { label: 'healthy', tone: 'ok' });
  assert.deepEqual(badge(status(), 'boom'), { label: 'unreadable', tone: 'warn' });
});

test('the tally names every outcome and the share distilled', () => {
  assert.equal(tally(null), 'reading the daemon…');
  assert.equal(tally(status({ ok: 0, dead: 0, retry: 0, dead_sessions: [] })), 'no sessions distilled yet');
  assert.equal(tally(status()), '43 distilled · 2 dead-lettered · 1 retrying — 93% distilled');
});

test('only dead letters whose transcript still exists are recoverable', () => {
  const r = recoverable(status().dead_sessions);
  assert.equal(r.length, 1);
  assert.equal(r[0].session_id, 'research-1800000000000000123-1');
  assert.equal(recoverable([dead({ session_gone: true })]).length, 0);
});

test('the retry label never promises more than is recoverable, and is empty when nothing is', () => {
  assert.equal(retryLabel(status()), 'Retry 1 recoverable of 2');
  assert.equal(retryLabel(status({ dead: 1, dead_sessions: [dead()] })), 'Retry all 1');
  assert.equal(retryLabel(status({ dead_sessions: [dead({ session_gone: true })] })), '');
  assert.equal(retryLabel(status({ dead: 0, dead_sessions: [] })), '');
  assert.equal(retryLabel(null), '');
});

test('a reason is shown as recorded, bounded; a dead letter from before reasons says so; a gone transcript says so first', () => {
  assert.equal(reasonFor(dead({ reason: 'parse: observations: invalid character' })), 'parse: observations: invalid character');
  assert.equal(reasonFor(dead()), 'no reason recorded — it died before reasons were kept');
  assert.equal(reasonFor(dead({ session_gone: true, reason: 'x' })), 'its transcript no longer exists — it cannot be re-queued');
  assert.equal(reasonFor(dead({ reason: 'a'.repeat(200) })).length, 161);
});

test('the last pass line, and the honest absence before the first pass since boot', () => {
  assert.equal(lastPassLine(undefined), 'no pass has run since the daemon started');
  assert.equal(
    lastPassLine({ at: '2026-12-20T12:58:00Z', distilled: 1, failed: 0, dead: 7 }, NOW),
    'last pass 2 min ago: 1 distilled, 0 failed, 7 dead-lettered',
  );
});

test('the re-queue outcome: what was re-queued, whether the worker woke, what was refused and why', () => {
  assert.equal(retryOutcome({ requeued: 0, dismissed: 0, kicked: false, refused: [] }), 'nothing to re-queue');
  assert.equal(
    retryOutcome({ requeued: 0, dismissed: 0, kicked: false, refused: [{ session_id: 'a', code: 'session_gone' }] }),
    'nothing re-queued — 1 refused (session_gone)',
  );
  assert.equal(retryOutcome({ requeued: 6, dismissed: 0, kicked: true, refused: [] }), '6 re-queued, the worker is awake');
  assert.equal(retryOutcome({ requeued: 2, dismissed: 0, kicked: false, refused: [] }), '2 re-queued, the next pass picks them up');
  assert.equal(
    retryOutcome({ requeued: 2, dismissed: 0, kicked: true, refused: [{ session_id: 'ok', code: 'already_distilled' }, { session_id: 'x', code: 'unknown_session' }] }),
    '2 re-queued, the worker is awake; 2 refused (already_distilled, unknown_session)',
  );
});

test('short ids keep the prefix and the last digits', () => {
  assert.equal(shortId('goal-1'), 'goal-1');
  assert.equal(shortId('research-1800000000000000123-1'), 'research-1…0123-1');
});

test('relative time: just now, minutes, hours, yesterday, days, then a date', () => {
  assert.equal(formatWhen('2026-12-20T12:59:40Z', NOW), 'just now');
  assert.equal(formatWhen('2026-12-20T12:58:00Z', NOW), '2 min ago');
  assert.equal(formatWhen('2026-12-20T11:00:00Z', NOW), '2 h ago');
  assert.equal(formatWhen('2026-12-19T13:00:00Z', NOW), 'yesterday');
  assert.equal(formatWhen('2026-12-15T13:00:00Z', NOW), '5 days ago');
  assert.equal(formatWhen('not a date', NOW), 'not a date');
});

test('gone dead letters are counted apart and their clearing is reported as what it is', () => {
  const sessions = [
    { session_id: 'a', attempts: 3, at: '2026-12-19T20:00:00Z', reason: 'llm: timeout', session_gone: true },
    { session_id: 'b', attempts: 3, at: '2026-12-19T20:01:00Z', reason: 'parse: x', session_gone: false },
    { session_id: 'c', attempts: 3, at: '2026-12-19T20:02:00Z', reason: '', session_gone: true },
  ];
  assert.deepEqual(gone(sessions).map((s) => s.session_id), ['a', 'c']);
  assert.deepEqual(recoverable(sessions).map((s) => s.session_id), ['b']);
  assert.equal(retryOutcome({ requeued: 0, dismissed: 2, kicked: false, refused: [] }), "2 gone sessions' markers cleared — nothing was left to retry");
  assert.equal(retryOutcome({ requeued: 0, dismissed: 1, kicked: false, refused: [] }), "1 gone session's marker cleared — nothing was left to retry");
});
