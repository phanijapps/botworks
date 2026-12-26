import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applySteering, steeringDelivered, type SteeringRecord } from '../../src/shared/sse/steering-status.ts';

test('steering lifecycle keeps exact text and distinguishes identical submissions', () => {
  let state: Record<string, SteeringRecord> = {};
  state = applySteering(state, { submission_id: 'a', status: 'queued', text: 'same\ntext' });
  state = applySteering(state, { submission_id: 'b', status: 'queued', text: 'same\ntext' });
  state = applySteering(state, { submission_id: 'a', status: 'dispatched' });
  state = applySteering(state, { submission_id: 'b', status: 'undelivered' });
  assert.equal(state.a.status, 'dispatched');
  assert.equal(state.b.status, 'undelivered');
  assert.equal(state.b.text, 'same\ntext');
  assert.deepEqual(applySteering(state, { submission_id: 'missing', status: 'unknown' }), state);
});

test('queued replay does not overwrite a known terminal result', () => {
  let state = applySteering({}, { submission_id: 'a', status: 'queued', text: 'one' });
  state = applySteering(state, { submission_id: 'a', status: 'unknown' });
  state = applySteering(state, { submission_id: 'a', status: 'queued', text: 'one' });
  assert.equal(state.a.status, 'unknown');
});

test('an in-flight instruction is delivered once, then confirmed, and replay never downgrades it', () => {
  let state = applySteering({}, { submission_id: 'a', status: 'queued', text: 'one' });
  assert.equal(steeringDelivered(state.a.status), false);
  state = applySteering(state, { submission_id: 'a', status: 'dispatched' });
  assert.equal(steeringDelivered(state.a.status), true);
  state = applySteering(state, { submission_id: 'a', status: 'confirmed' });
  assert.equal(state.a.status, 'confirmed');
  // Replayed or late earlier events cannot move it back.
  state = applySteering(state, { submission_id: 'a', status: 'dispatched' });
  state = applySteering(state, { submission_id: 'a', status: 'queued', text: 'one' });
  assert.equal(state.a.status, 'confirmed');
});

test('an in-flight instruction that fails or is cancelled resolves to unknown', () => {
  let state = applySteering({}, { submission_id: 'a', status: 'queued', text: 'one' });
  state = applySteering(state, { submission_id: 'a', status: 'dispatched' });
  state = applySteering(state, { submission_id: 'a', status: 'unknown' });
  assert.equal(state.a.status, 'unknown');
  assert.equal(steeringDelivered(state.a.status), false);
});

test('a legacy dispatched-only record counts as delivered', () => {
  // Before confirmed existed, dispatched was written only after a response.
  let state = applySteering({}, { submission_id: 'a', status: 'queued', text: 'one' });
  state = applySteering(state, { submission_id: 'a', status: 'dispatched' });
  assert.equal(steeringDelivered(state.a.status), true);
  assert.equal(steeringDelivered('undelivered'), false);
});

test('a terminal state is final: no other terminal state replaces it', () => {
  let state = applySteering({}, { submission_id: 'a', status: 'queued', text: 'one' });
  state = applySteering(state, { submission_id: 'a', status: 'confirmed' });
  state = applySteering(state, { submission_id: 'a', status: 'unknown' });
  state = applySteering(state, { submission_id: 'a', status: 'undelivered' });
  assert.equal(state.a.status, 'confirmed');
  state = applySteering(state, { submission_id: 'a', status: 'confirmed' });
  assert.equal(state.a.status, 'confirmed');
});
