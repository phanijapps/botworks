// Unit tests for the rail peek's reducer and placement (rail-peek task 1.1):
// every row of design.md's interaction table, run with node:test.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { LEFT } from '../../src/app/layout-rules.ts';
import { PEEK, initialPeek, peekPlace, reduce, type PeekEvent, type PeekState } from '../../src/app/rail-peek-rules.ts';

/** Run a sequence from the initial state; return the last (state, effects). */
function run(events: PeekEvent[], from: PeekState = initialPeek): { state: PeekState; effects: string[] } {
  let acc = { state: from, effects: [] as string[] };
  for (const e of events) acc = reduce(acc.state, e);
  return acc;
}
const open = run([{ type: 'arrow-right', ward: 'stock' }]).state;
const intent = run([{ type: 'pointer-enter', ward: 'stock' }]).state;
const hoverOpen = run([{ type: 'pointer-enter', ward: 'stock' }, { type: 'intent-elapsed' }]).state;

test('constants: the intent delay, the grace, the margin, the width = the expanded default', () => {
  assert.equal(PEEK.intentMs, 400);
  assert.equal(PEEK.graceMs, 120);
  assert.equal(PEEK.width, LEFT.default);
});

test('closed: a mouse enter starts the intent; a leave before the delay cancels it; nothing else moves it', () => {
  const e = run([{ type: 'pointer-enter', ward: 'stock' }]);
  assert.equal(e.state.phase, 'intent');
  assert.equal(e.state.ward, 'stock');
  assert.deepEqual(e.effects, ['start-intent']);
  const cancelled = run([{ type: 'pointer-enter', ward: 'stock' }, { type: 'pointer-leave' }]);
  assert.equal(cancelled.state.phase, 'closed');
  assert.deepEqual(cancelled.effects, ['cancel-intent']);
  // a stale timer / grace / escape / focus-out / arrow-left / activate in closed: no-ops
  for (const ev of [{ type: 'intent-elapsed' }, { type: 'grace-elapsed' }, { type: 'escape' }, { type: 'arrow-left' }, { type: 'activate' }, { type: 'pointer-leave' }] as PeekEvent[]) {
    const r = run([ev]);
    assert.equal(r.state.phase, 'closed', ev.type);
    assert.deepEqual(r.effects, [], ev.type);
  }
});

test('intent: the delay opens; → opens too (cancelling the timer); Escape cancels and dismisses the tooltip', () => {
  assert.equal(hoverOpen.phase, 'open');
  assert.equal(hoverOpen.ward, 'stock');
  const viaKey = run([{ type: 'pointer-enter', ward: 'stock' }, { type: 'arrow-right', ward: 'stock' }]);
  assert.equal(viaKey.state.phase, 'open');
  assert.deepEqual(viaKey.effects, ['cancel-intent', 'focus-first']);
  // → from CLOSED cancels nothing (the tooltip's grace must still run its course)
  assert.deepEqual(run([{ type: 'arrow-right', ward: 'stock' }]).effects, ['focus-first']);
  const esc = run([{ type: 'pointer-enter', ward: 'stock' }, { type: 'escape' }]);
  assert.equal(esc.state.phase, 'closed');
  assert.deepEqual(esc.effects, ['cancel-intent', 'dismiss-tooltip']);
  // re-entering the icon restarts the timer
  const again = run([{ type: 'pointer-enter', ward: 'stock' }, { type: 'pointer-enter', ward: 'stock' }]);
  assert.deepEqual(again.effects, ['cancel-intent', 'start-intent']);
  // focus leaving the li while the pointer rests on the icon cancels the intent
  const out = run([{ type: 'pointer-enter', ward: 'stock' }, { type: 'focus-out', related: 'outside' }]);
  assert.equal(out.state.phase, 'closed');
});

test('open: → is idempotent (focus-first); ← closes and refocuses the icon; activate and rail-gone close', () => {
  const r = run([{ type: 'arrow-right', ward: 'stock' }], open);
  assert.equal(r.state.phase, 'open');
  assert.deepEqual(r.effects, ['focus-first']);
  const l = run([{ type: 'arrow-left' }], open);
  assert.equal(l.state.phase, 'closed');
  assert.deepEqual(l.effects, ['close', 'focus-icon']);
  assert.deepEqual(run([{ type: 'activate' }], open).effects, ['close']);
  assert.deepEqual(run([{ type: 'rail-gone' }], open).effects, ['close']);
  assert.deepEqual(run([{ type: 'rail-gone' }], intent).effects, ['cancel-intent']);
  // a stale intent timer in open is ignored
  assert.deepEqual(run([{ type: 'intent-elapsed' }], open).effects, []);
});

test('open: the pointer crossing onto the peek keeps it; leaving both closes after the grace', () => {
  // icon → peek: the leave starts the grace, the peek's enter cancels it (and the tooltip's timer)
  // a HOVER-opened peek (no focus inside) — a →-opened one is held by focus
  const left = run([{ type: 'pointer-leave' }], hoverOpen);
  assert.deepEqual(left.effects, ['start-grace']);
  const cross = run([{ type: 'peek-enter' }], left.state);
  assert.deepEqual(cross.effects, ['cancel-leave']);
  assert.equal(cross.state.overPeek, true);
  assert.equal(run([{ type: 'grace-elapsed' }], cross.state).state.phase, 'open'); // held by the pointer
  const gone = run([{ type: 'pointer-leave' }, { type: 'peek-enter' }, { type: 'peek-leave' }, { type: 'grace-elapsed' }], hoverOpen);
  assert.equal(gone.state.phase, 'closed');
  assert.deepEqual(gone.effects[gone.effects.length - 1], 'close');
  // the pointer coming back to the icon cancels a pending grace
  assert.deepEqual(run([{ type: 'pointer-enter', ward: 'stock' }], hoverOpen).effects, ['cancel-leave']);
  // focus on the ICON alone does not hold a hover-opened peek against the pointer leaving…
  const iconFocused = { ...hoverOpen, focusInside: false };
  assert.equal(run([{ type: 'pointer-leave' }, { type: 'grace-elapsed' }], iconFocused).state.phase, 'closed');
  // …but focus INSIDE the peek does (WCAG 1.4.13 persistent)
  const inside = run([{ type: 'focus-in', target: 'peek' }], hoverOpen);
  assert.equal(inside.state.focusInside, true);
  assert.equal(run([{ type: 'pointer-leave' }, { type: 'grace-elapsed' }], inside.state).state.phase, 'open');
  // Tab back onto the icon keeps it open; focus-in on the icon clears the flag
  const back = run([{ type: 'focus-in', target: 'icon' }], inside.state);
  assert.equal(back.state.phase, 'open');
  assert.equal(back.state.focusInside, false);
});

test('open: Escape closes, dismisses the icon tooltip, and refocuses the icon only when focus was inside', () => {
  const hover = run([{ type: 'escape' }], hoverOpen);
  assert.equal(hover.state.phase, 'closed');
  assert.deepEqual(hover.effects, ['close', 'dismiss-tooltip']);
  const kb = run([{ type: 'escape' }], open);
  assert.deepEqual(kb.effects, ['close', 'dismiss-tooltip', 'focus-icon']);
});

test('open: focus-out closes only for a real target outside; a null relatedTarget (WKWebView) never closes', () => {
  assert.deepEqual(run([{ type: 'focus-out', related: 'outside' }], open).effects, ['close']);
  const none = run([{ type: 'focus-out', related: 'none' }], open);
  assert.equal(none.state.phase, 'open');
  assert.deepEqual(none.effects, []);
});

test('placement: hang from the icon when room remains below; bottom-anchor otherwise; never above the margin', () => {
  const m = PEEK.margin;
  assert.deepEqual(peekPlace(100, 128, 800), { anchor: 'top', top: 100, maxHeight: 800 - 100 - m });
  // 800 − 680 − 8 = 112 < 200 → bottom-anchored
  assert.deepEqual(peekPlace(652, 680, 800), { anchor: 'bottom', bottom: m, maxHeight: 800 - 2 * m });
  // exactly the minimum room still hangs; one pixel less flips
  assert.equal(peekPlace(584, 592, 800).anchor, 'top'); // 800 − 592 − 8 = 200
  assert.equal(peekPlace(585, 593, 800).anchor, 'bottom'); // 199
  // the measured rail (768×480): the lowest visible icon sits on the list's
  // bottom edge (y 249–291), ≈181 px above the viewport bottom → it flips up
  assert.deepEqual(peekPlace(249, 291, 480), { anchor: 'bottom', bottom: m, maxHeight: 480 - 2 * m });
  // a degenerate viewport never yields a negative box above the margin
  const tiny = peekPlace(0, 20, 100);
  assert.ok((tiny.anchor === 'top' ? tiny.top : tiny.bottom) >= 0);
  assert.ok(tiny.maxHeight > 0);
});

test('open: the pointer moving to ANOTHER ward\'s icon yields — close + that ward\'s intent — unless focus holds the peek (→-opened)', () => {
  const sw = run([{ type: 'pointer-enter', ward: 'briefs' }], hoverOpen);
  assert.equal(sw.state.phase, 'intent');
  assert.equal(sw.state.ward, 'briefs');
  assert.deepEqual(sw.effects, ['close', 'start-intent']);
  // the same ward's icon: stays open, a pending grace is cancelled
  assert.deepEqual(run([{ type: 'pointer-enter', ward: 'stock' }], hoverOpen).effects, ['cancel-leave']);
  // a →-opened peek (focus inside) is not taken away by the pointer
  const held = run([{ type: 'pointer-enter', ward: 'briefs' }], open);
  assert.equal(held.state.phase, 'open');
  assert.equal(held.state.ward, 'stock');
  assert.deepEqual(held.effects, ['cancel-leave']);
});
