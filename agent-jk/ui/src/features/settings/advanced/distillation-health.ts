// Pure derivations for the distillation health card (knowledge-graph A4):
// the badge, the one-line tally, which dead letters are recoverable, and
// what a re-queue did. Everything the card decides lives here, unit-tested;
// the card only renders. No Svelte, no fetch.

import type { DistillationDeadSession, DistillationPass, DistillationStatus, DistillationRetryResponse } from '../../../shared/api/client';
export type { DistillationDeadSession, DistillationPass, DistillationStatus, DistillationRetryResponse };

export type HealthBadge = { label: string; tone: 'ok' | 'warn' | '' };

/** The badge a collapsed card shows: dead letters are the one state that
 *  needs the operator, so they win over everything else. */
export function badge(status: DistillationStatus | null, error: string): HealthBadge {
  if (error) return { label: 'unreadable', tone: 'warn' };
  if (!status) return { label: 'unknown', tone: '' };
  if (status.dead > 0) return { label: `${status.dead} dead-lettered`, tone: 'warn' };
  if (status.retry > 0) return { label: 'retrying', tone: '' };
  return { label: 'healthy', tone: 'ok' };
}

/** The one-line summary: what became of every session the worker has seen. */
export function tally(status: DistillationStatus | null): string {
  if (!status) return 'reading the daemon…';
  const total = status.ok + status.dead + status.retry;
  if (total === 0) return 'no sessions distilled yet';
  const share = Math.round((status.ok / total) * 100);
  return `${status.ok} distilled · ${status.dead} dead-lettered · ${status.retry} retrying — ${share}% distilled`;
}

/** A dead letter is recoverable when its transcript still exists: the
 *  daemon marks one whose session was cleared, and a retry must fail. */
export function recoverable(sessions: DistillationDeadSession[]): DistillationDeadSession[] {
  return sessions.filter((s) => !s.session_gone);
}

/** The dead letters whose sessions no longer exist: nothing to retry — their
 *  markers can only be cleared, or they sit on the health surface forever. */
export function gone(sessions: DistillationDeadSession[]): DistillationDeadSession[] {
  return sessions.filter((s) => s.session_gone);
}

/** The re-queue button's label: never "retry all" when only some can be. */
export function retryLabel(status: DistillationStatus | null): string {
  if (!status || status.dead === 0) return '';
  const n = recoverable(status.dead_sessions).length;
  if (n === 0) return '';
  return n === status.dead ? `Retry all ${n}` : `Retry ${n} recoverable of ${status.dead}`;
}

/** Why a dead letter died, in the operator's words: the recorded reason
 *  (A3), or an honest "before reasons were recorded". */
export function reasonFor(s: DistillationDeadSession): string {
  if (s.session_gone) return 'its transcript no longer exists — it cannot be re-queued';
  const reason = (s.reason ?? '').trim();
  if (reason === '') return 'no reason recorded — it died before reasons were kept';
  return reason.length > 160 ? reason.slice(0, 160) + '…' : reason;
}

/** The last pass as one line; absent until one has run since boot. */
export function lastPassLine(pass: DistillationPass | undefined, now: number = Date.now()): string {
  if (!pass) return 'no pass has run since the daemon started';
  return `last pass ${formatWhen(pass.at, now)}: ${pass.distilled} distilled, ${pass.failed} failed, ${pass.dead} dead-lettered`;
}

/** What a re-queue did, in one line — including the case where the worker
 *  was woken too recently and the next tick picks the sessions up anyway. */
export function retryOutcome(res: DistillationRetryResponse): string {
  if (res.dismissed > 0) return `${res.dismissed} gone session${res.dismissed === 1 ? "'s" : "s'"} marker${res.dismissed === 1 ? '' : 's'} cleared — nothing was left to retry`;
  const refused = res.refused.length;
  const who = res.kicked ? 'the worker is awake' : 'the next pass picks them up';
  if (res.requeued === 0) {
    return refused > 0 ? `nothing re-queued — ${refused} refused (${res.refused.map((r) => r.code).join(', ')})` : 'nothing to re-queue';
  }
  return `${res.requeued} re-queued, ${who}${refused > 0 ? `; ${refused} refused (${res.refused.map((r) => r.code).join(', ')})` : ''}`;
}

/** A short id for the list: the daemon's ids carry a type prefix and a
 *  long number; the operator recognises the prefix and the last digits. */
export function shortId(id: string): string {
  if (id.length <= 24) return id;
  return id.slice(0, 10) + '…' + id.slice(-6);
}

/** A relative "when" for a timestamp: "3 min ago", "2 h ago", "yesterday",
 *  else the short date. Never a bare ISO string. */
export function formatWhen(iso: string, now: number = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  const s = Math.max(0, Math.round((now - t) / 1000));
  if (s < 60) return 'just now';
  const m = Math.round(s / 60);
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 24) return `${h} h ago`;
  const d = Math.round(h / 24);
  if (d === 1) return 'yesterday';
  if (d < 30) return `${d} days ago`;
  return new Date(t).toLocaleDateString();
}
