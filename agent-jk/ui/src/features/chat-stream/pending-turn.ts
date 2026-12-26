// The optimistic turn: between pressing Enter and the user's row landing
// in the transcript, the thread must still show the message — as the turn
// that is LIVE — and the previous turn must stop being live.
//
// Why this exists: a research session writes its user row only AFTER
// intent analysis (measured: Enter at 23:27:37, row persisted 23:27:40.6).
// In that window the old code marked the LAST EXISTING turn live — the
// previous one — so the new message was nowhere and the old turn's
// narration replayed as if it answered the new question (2026-12-01).
//
// "Landed" is decided by SEQUENCE, not content: the row is ours when its
// seq is beyond the newest seq the transcript had when the send began.
// (Content alone would misread a re-sent identical message as landed.)
//
// Pure: takes the durable turns and the in-flight send, returns what to
// render. Unit-tested in tests/unit/pending-turn.test.ts.

export type TurnLike = {
  key: string;
  /** The durable user row; the optimistic turn carries only its text. */
  user: { content: string; seq?: number } | null;
  rows: unknown[];
  answers: unknown[];
  live: boolean;
};

export type PendingSend = {
  /** The message text exactly as sent. */
  text: string;
  /** Newest transcript seq when the send began (0 when the thread was empty). */
  afterSeq: number;
};

export const PENDING_TURN_KEY = 'pending-send';

/** True once the transcript holds our row: a user row past the anchor with
 *  our text. It is usually the LAST turn; but after a session switch and
 *  return (or a steer row landing after ours) it need not be — the
 *  optimistic bubble must still yield to the real one wherever it sits. */
function landed(turns: TurnLike[], pending: PendingSend): boolean {
  for (let i = turns.length - 1; i >= 0; i--) {
    const u = turns[i].user;
    if (!u) continue;
    if ((u.seq ?? -1) <= pending.afterSeq) break; // past the anchor only
    if (u.content.trim() === pending.text.trim()) return true;
  }
  return false;
}

/**
 * @param turns the turns built from the transcript (oldest first)
 * @param pending the in-flight send, or null when nothing is being sent
 */
export function withPendingTurn<T extends TurnLike>(turns: T[], pending: PendingSend | null): T[] {
  if (!pending) return turns;
  if (landed(turns, pending)) {
    // The durable turn holding our row is now the live one; nothing else is.
    let at = -1;
    for (let i = turns.length - 1; i >= 0; i--) if (turns[i].user?.content.trim() === pending.text.trim() && (turns[i].user?.seq ?? -1) > pending.afterSeq) { at = i; break; }
    return turns.map((t, i) => (i === at ? { ...t, live: true } : { ...t, live: false }));
  }
  // Not landed yet: the previous turns are history — none is live — and
  // our message is the new, live turn at the end.
  const settled = turns.map((t) => (t.live ? { ...t, live: false } : t));
  const optimistic: TurnLike = { key: PENDING_TURN_KEY, user: { content: pending.text }, rows: [], answers: [], live: true };
  return [...settled, optimistic as unknown as T];
}

/** True while the message is sent but its row has not landed yet — the
 *  composer's "taken" acknowledgment holds through this window. */
export function awaitingRow<T extends TurnLike>(turns: T[], pending: PendingSend | null): boolean {
  if (!pending) return false;
  return !landed(turns, pending);
}
