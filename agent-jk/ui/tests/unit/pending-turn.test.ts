import { test } from 'node:test';
import assert from 'node:assert/strict';
import { withPendingTurn, awaitingRow, PENDING_TURN_KEY } from '../../src/features/chat-stream/pending-turn.ts';

type T = { key: string; user: { content: string; seq?: number } | null; rows: unknown[]; answers: unknown[]; live: boolean };
const t = (key: string, content: string | null, seq?: number, live = false): T => ({ key, user: content === null ? null : { content, seq }, rows: [], answers: [], live });

test('no send in flight: turns pass through untouched (same identity)', () => {
  const turns = [t('a', 'first', 1), t('b', 'second', 3, true)];
  assert.equal(withPendingTurn(turns, null), turns);
  assert.equal(awaitingRow(turns, null), false);
});

test('a send in flight appends the optimistic turn as the ONLY live one', () => {
  const turns = [t('a', 'first', 1, true), t('b', 'second', 3)];
  const p = { text: 'third', afterSeq: 4 };
  const out = withPendingTurn(turns, p);
  assert.equal(out.length, 3);
  assert.deepEqual(out.map((x) => x.live), [false, false, true], 'the previous turn must stop being live');
  assert.equal(out[2].key, PENDING_TURN_KEY);
  assert.equal(out[2].user?.content, 'third');
  assert.equal(awaitingRow(turns, p), true);
});

test('once the durable row lands the optimistic turn is gone and THAT turn is live', () => {
  const p = { text: 'third', afterSeq: 4 };
  const turns = [t('a', 'first', 1), t('b', 'third', 5)];
  const out = withPendingTurn(turns, p);
  assert.equal(out.length, 2);
  assert.deepEqual(out.map((x) => x.live), [false, true]);
  assert.equal(awaitingRow(turns, p), false);
});

test('a RE-SENT identical message is NOT mistaken for landed: the old row is before the anchor', () => {
  // The user sends "same" again. The previous turn already holds "same"
  // (seq 2); the new row (seq 5) has not landed yet — the transcript the
  // client currently has ends at the old turn.
  const p = { text: 'same', afterSeq: 2 };
  const turns = [t('a', 'same', 2)];
  const out = withPendingTurn(turns, p);
  assert.equal(out.length, 2, 'the optimistic turn must still be appended');
  assert.equal(out[1].key, PENDING_TURN_KEY);
  assert.equal(awaitingRow(turns, p), true);
  // …and when the NEW row lands it is recognised by its seq.
  const landedTurns = [t('a', 'same', 2), t('b', 'same', 5)];
  assert.equal(awaitingRow(landedTurns, p), false);
  assert.deepEqual(withPendingTurn(landedTurns, p).map((x) => x.live), [false, true]);
});

test('the landed match ignores surrounding whitespace (the daemon trims)', () => {
  const turns = [t('a', 'third', 5)];
  assert.equal(awaitingRow(turns, { text: '  third  ', afterSeq: 4 }), false);
});

test('a row past the anchor with DIFFERENT text is not ours (a steer row, say)', () => {
  const turns = [t('a', 'something else', 5)];
  assert.equal(awaitingRow(turns, { text: 'third', afterSeq: 4 }), true);
});

test('an empty transcript: the first message is pending until its row lands', () => {
  const p = { text: 'hello', afterSeq: 0 };
  assert.equal(withPendingTurn([], p).length, 1);
  assert.equal(awaitingRow([], p), true);
  assert.equal(awaitingRow([t('a', 'hello', 1)], p), false);
});

test('after a session switch and return our row is not the last turn — still landed, and only IT is live', () => {
  // Send "long question" (anchor 0); while live the user switches away and
  // back; meanwhile a steer row landed after ours. The transcript now ends
  // with the steer, not our message — the optimistic bubble must be gone
  // (sessions.spec: "switching sessions mid-send does not leak").
  const p = { text: 'long question', afterSeq: 0 };
  const turns = [t('a', 'long question', 1), t('b', 'a steer', 3)];
  const out = withPendingTurn(turns, p);
  assert.equal(out.length, 2, 'no phantom optimistic turn');
  assert.deepEqual(out.map((x) => x.live), [true, false], 'the turn holding our row is the live one');
  assert.equal(awaitingRow(turns, p), false);
});
