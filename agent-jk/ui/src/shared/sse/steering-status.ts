import type { components } from '../api/schema';

export type SteeringEvent = components['schemas']['SteeringEvent'];
export type SteeringRecord = { id: string; text: string; status: SteeringEvent['status']; hasAttachments?: boolean };

// Lifecycle order. A later event never downgrades an earlier one on replay,
// and the three terminal states are all final.
const rank: Record<SteeringEvent['status'], number> = { queued: 0, dispatched: 1, confirmed: 2, unknown: 2, undelivered: 2, withdrawn: 2 };

/** True once the instruction is known to have reached a model request. */
export function steeringDelivered(status: SteeringEvent['status']): boolean {
  // Before `confirmed` existed, `dispatched` was recorded only after a
  // response was observed, so a dispatched record is delivered too.
  // In-flight dispatched instructions resolve to confirmed or unknown.
  return status === 'dispatched' || status === 'confirmed';
}

/** Fold durable events by submission identity, including identical text. */
export function applySteering(records: Record<string, SteeringRecord>, event: SteeringEvent): Record<string, SteeringRecord> {
  const previous = records[event.submission_id];
  if (event.status === 'queued') {
    if (previous || (event.text === undefined && !event.has_attachments)) return records;
    const record: SteeringRecord = { id: event.submission_id, text: event.text ?? '', status: 'queued' };
    if (event.has_attachments) record.hasAttachments = true;
    return { ...records, [event.submission_id]: record };
  }
  if (!previous || rank[event.status] < rank[previous.status]) return records;
  // A different terminal state never replaces an earlier one: the engine
  // records exactly one, and replay must agree with it.
  if (rank[event.status] === rank[previous.status] && event.status !== previous.status) return records;
  return { ...records, [event.submission_id]: { ...previous, status: event.status } };
}
