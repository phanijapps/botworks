// The rail peek's DECISIONS (rail-peek design.md "The interaction model"
// — ONE transient surface per control). Pure reducer + placement: no runes,
// no DOM, no timers. Sidebar.svelte holds the state, performs the effects
// (timers, focus) and renders; every row of the design's table is a unit
// test in tests/unit/rail-peek-rules.test.ts.
import { LEFT } from './layout-rules.ts';

/** Timing and geometry constants (design.md D-R2 / D-R6). */
export const PEEK = {
  /** Hover-intent delay: a pointer resting on a ward icon this long opens the peek. */
  intentMs: 400,
  /** After the pointer leaves the icon or the peek, how long before it closes. */
  graceMs: 120,
  /** The viewport margin the peek never crosses. */
  margin: 8,
  /** Hang the peek from the icon unless at least this much room remains below
   *  its bottom edge. Measured (768×480): the rail's footer block (Wards ·
   *  Memory · Schedules · Settings) leaves ≈221 px under the lowest visible
   *  icon (≈181 before the Memory row, memory-browse) — at or above this
   *  threshold, so the lowest icon HANGS there now; the flip-up branch is
   *  the reducer unit table's. */
  minUsableHeight: 200,
  /** The flyout's width: the expanded sidebar's default. */
  width: LEFT.default,
} as const;

export type PeekPhase = 'closed' | 'intent' | 'open';
export type PeekState = {
  phase: PeekPhase;
  /** The ward the intent or open peek is about; null when closed. */
  ward: string | null;
  /** The pointer is over the flyout. */
  overPeek: boolean;
  /** Focus is inside the flyout (focus on the icon alone does not count). */
  focusInside: boolean;
};
export const initialPeek: PeekState = { phase: 'closed', ward: null, overPeek: false, focusInside: false };

/** What the pointer, the keyboard or the layout did. `focus-out` carries
 *  where focus went: outside the ward <li>, nowhere (WKWebView buttons take
 *  no focus on click — never a close), or back onto the icon. */
export type PeekEvent =
  | { type: 'pointer-enter'; ward: string }
  | { type: 'pointer-leave' }
  | { type: 'peek-enter' }
  | { type: 'peek-leave' }
  | { type: 'intent-elapsed' }
  | { type: 'grace-elapsed' }
  | { type: 'arrow-right'; ward: string }
  | { type: 'arrow-left' }
  | { type: 'escape' }
  | { type: 'focus-in'; target: 'peek' | 'icon' }
  | { type: 'focus-out'; related: 'outside' | 'none' }
  | { type: 'activate' }
  | { type: 'rail-gone' };

/** What Sidebar.svelte must do after an event. */
export type PeekEffect =
  | 'start-intent'
  | 'cancel-intent'
  | 'start-grace'
  | 'cancel-leave'
  | 'close'
  | 'focus-first'
  | 'focus-icon'
  | 'dismiss-tooltip';

export function reduce(s: PeekState, e: PeekEvent): { state: PeekState; effects: PeekEffect[] } {
  const keep = (effects: PeekEffect[]): { state: PeekState; effects: PeekEffect[] } => ({ state: s, effects });
  const to = (phase: PeekPhase, ward: string | null, extra: Partial<PeekState>, effects: PeekEffect[]) => (
    { state: { ...s, phase, ward, ...extra }, effects }
  );
  switch (e.type) {
    // --- pointer ---------------------------------------------------------
    case 'pointer-enter':
      if (s.phase === 'closed') return to('intent', e.ward, { overPeek: false, focusInside: false }, ['start-intent']);
      if (s.phase === 'intent') return to('intent', e.ward, {}, ['cancel-intent', 'start-intent']); // restart
      if (e.ward !== s.ward && !s.focusInside) {
        // Another ward's icon: that ward gets its own intent — the open peek
        // (hover's) yields. A →-opened peek is held by focus and stays.
        return to('intent', e.ward, { overPeek: false, focusInside: false }, ['close', 'start-intent']);
      }
      return keep(['cancel-leave']); // open, same ward: the pointer came back to the icon
    case 'pointer-leave':
      if (s.phase === 'intent') return to('closed', null, {}, ['cancel-intent']);
      if (s.phase === 'open') return keep(['start-grace']);
      return keep([]);
    case 'peek-enter':
      return s.phase === 'open' ? to('open', s.ward, { overPeek: true }, ['cancel-leave']) : keep([]);
    case 'peek-leave':
      return s.phase === 'open' ? to('open', s.ward, { overPeek: false }, ['start-grace']) : keep([]);
    case 'intent-elapsed':
      return s.phase === 'intent' ? to('open', s.ward, {}, []) : keep([]); // a stale timer
    case 'grace-elapsed':
      // Close only when neither the pointer nor focus holds it. Focus on the
      // ICON alone does not: a hover-opened peek is hover's (→ reopens it).
      if (s.phase === 'open' && !s.overPeek && !s.focusInside) return to('closed', null, {}, ['close']);
      return keep([]);
    // --- keyboard --------------------------------------------------------
    case 'arrow-right':
      // → means "open AND move focus in": focusInside is true from here, so a
      // following Escape returns focus to the icon and a pointer leave cannot
      // close it (WCAG 1.4.13 persistent).
      if (s.phase === 'open') return to('open', s.ward, { focusInside: true }, ['focus-first']); // idempotent
      // From intent the timer is cancelled; from closed nothing is — never the
      // tooltip's grace here (a pointer that just left must still lose its
      // tooltip), only the peek's own close cancels that shared timer.
      return to('open', e.ward, { overPeek: false, focusInside: true }, s.phase === 'intent' ? ['cancel-intent', 'focus-first'] : ['focus-first']);
    case 'arrow-left':
      return s.phase === 'open' ? to('closed', null, {}, ['close', 'focus-icon']) : keep([]);
    case 'escape':
      if (s.phase === 'open') {
        // Dismiss the icon's tooltip with the peek: with the pointer still on
        // the icon an un-yielded tipKey would pop it straight back.
        const effects: PeekEffect[] = ['close', 'dismiss-tooltip'];
        if (s.focusInside) effects.push('focus-icon');
        return to('closed', null, {}, effects);
      }
      if (s.phase === 'intent') return to('closed', null, {}, ['cancel-intent', 'dismiss-tooltip']);
      return keep([]);
    // --- focus -----------------------------------------------------------
    case 'focus-in':
      return to(s.phase, s.ward, { focusInside: e.target === 'peek' }, []);
    case 'focus-out':
      if (s.phase === 'open' && e.related === 'outside') return to('closed', null, {}, ['close']);
      if (s.phase === 'intent' && e.related === 'outside') return to('closed', null, {}, ['cancel-intent']);
      return keep([]); // 'none' is never a close
    // --- the world -------------------------------------------------------
    case 'activate':
      return s.phase === 'open' ? to('closed', null, {}, ['close']) : keep([]);
    case 'rail-gone':
      if (s.phase === 'intent') return to('closed', null, {}, ['cancel-intent']);
      return s.phase === 'open' ? to('closed', null, {}, ['close']) : keep([]);
  }
}

/** Where the flyout goes, from the icon's box alone — no measurement of
 *  the flyout, so no first-frame jump. Hangs from the icon's top when at
 *  least `minUsableHeight` remains below its bottom edge; otherwise it is
 *  bottom-anchored to the viewport and scrolls internally either way. */
export type PeekPlace =
  | { anchor: 'top'; top: number; maxHeight: number }
  | { anchor: 'bottom'; bottom: number; maxHeight: number };
export function peekPlace(iconTop: number, iconBottom: number, viewportH: number): PeekPlace {
  const below = viewportH - iconBottom - PEEK.margin;
  if (below >= PEEK.minUsableHeight) return { anchor: 'top', top: iconTop, maxHeight: viewportH - iconTop - PEEK.margin };
  return { anchor: 'bottom', bottom: PEEK.margin, maxHeight: viewportH - 2 * PEEK.margin };
}
