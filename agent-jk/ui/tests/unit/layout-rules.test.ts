// Unit tests for the layout arithmetic (workspace-panels task 1.1):
// the worked numbers of design.md "Sizing policy", run with node:test
// (Node's type stripping — no build step).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  CENTRE_FLOOR,
  LEFT,
  RAIL_WIDTH,
  RIGHT,
  clampLeftWidth,
  clampRightWidth,
  computeLayout,
  effectiveTab,
  gridTracks,
  type LayoutPrefs,
} from '../../src/app/layout-rules.ts';

const defaults: LayoutPrefs = { leftMode: 'expanded', leftWidth: LEFT.default, rightMode: 'closed', rightWidth: RIGHT.default };
const layout = (p: Partial<LayoutPrefs>, w: number, drawer: 'left' | 'right' | null = null) =>
  computeLayout({ ...defaults, ...p }, w, drawer);

test('defaults: 260 left, 320 right, a 48px rail, breakpoints 768 / 1280', () => {
  const v = layout({}, 1440);
  assert.equal(v.leftW, 260);
  assert.equal(v.rightW, 0);
  assert.equal(v.wideL, true);
  assert.equal(v.wideR, true);
  assert.equal(layout({}, 1280).wideR, true);
  assert.equal(layout({}, 1279).wideR, false);
  assert.equal(layout({}, 768).wideL, true);
  assert.equal(layout({}, 767).wideL, false);
  assert.equal(layout({ leftMode: 'rail' }, 1440).leftW, RAIL_WIDTH);
  assert.equal(layout({ leftMode: 'hidden' }, 1440).leftW, 0);
});

test('worked number: 768 with a 480 preference caps the left at 408 so the centre keeps 360', () => {
  const v = layout({ leftWidth: 480 }, 768);
  assert.equal(v.leftMax, 408);
  assert.equal(v.leftW, 408);
  assert.equal(768 - v.leftW, CENTRE_FLOOR);
  // The preference is untouched by the cap: a wider window returns it.
  assert.equal(layout({ leftWidth: 480 }, 1440).leftW, 480);
});

test('worked number: 1280 with 480/560 → left 360 (capped), right 560 (its preference)', () => {
  const v = layout({ leftWidth: 480, rightMode: 'docked', rightWidth: RIGHT.max }, 1280);
  assert.equal(v.leftMax, 1280 - 560 - CENTRE_FLOOR);
  assert.equal(v.leftW, 360);
  assert.equal(v.rightMax, 560);
  assert.equal(v.rightW, 560);
  assert.equal(1280 - v.leftW - v.rightW, CENTRE_FLOOR);
});

test('collapsing the left never grows the right past its preference', () => {
  const prefs = { rightMode: 'docked' as const, rightWidth: RIGHT.max };
  const expanded = layout({ ...prefs, leftMode: 'expanded', leftWidth: 480 }, 1280);
  const rail = layout({ ...prefs, leftMode: 'rail' }, 1280);
  const hidden = layout({ ...prefs, leftMode: 'hidden' }, 1280);
  assert.equal(rail.leftW, RAIL_WIDTH);
  assert.equal(hidden.leftW, 0);
  assert.ok(rail.rightMax >= RIGHT.max);
  assert.equal(rail.rightW, expanded.rightW); // 560, not the relaxed cap (872)
  assert.equal(hidden.rightW, RIGHT.max);
  // The centre gains exactly what the left gave up.
  assert.equal(1280 - rail.leftW - rail.rightW, 1280 - expanded.leftW - expanded.rightW + (expanded.leftW - rail.leftW));
});

test('a capped left returns to its preference when the right closes or shrinks', () => {
  const capped = layout({ leftWidth: 480, rightMode: 'docked', rightWidth: RIGHT.max }, 1280);
  assert.equal(capped.leftW, 360);
  const closed = layout({ leftWidth: 480, rightMode: 'closed', rightWidth: RIGHT.max }, 1280);
  assert.equal(closed.leftW, 480);
  const shrunk = layout({ leftWidth: 480, rightMode: 'docked', rightWidth: 320 }, 1280);
  assert.equal(shrunk.leftW, 480);
  // With the right at its preference the left fits only at 400:
  assert.equal(layout({ leftWidth: 480, rightMode: 'docked', rightWidth: 520 }, 1280).leftW, 400);
});

test('the right panel keeps its minimum and the centre its floor at every width from 1280 up', () => {
  for (let w = 1280; w <= 1920; w += 7) {
    for (const leftWidth of [LEFT.min, 260, LEFT.max]) {
      for (const rightWidth of [RIGHT.min, 320, RIGHT.max]) {
        const v = layout({ leftWidth, rightMode: 'docked', rightWidth }, w);
        assert.ok(v.leftW >= LEFT.min && v.leftW <= LEFT.max, `left ${v.leftW} at ${w}`);
        assert.ok(v.rightW >= RIGHT.min && v.rightW <= RIGHT.max, `right ${v.rightW} at ${w}`);
        assert.ok(w - v.leftW - v.rightW >= CENTRE_FLOOR, `centre ${w - v.leftW - v.rightW} at ${w}`);
      }
    }
  }
  for (let w = 768; w < 1280; w += 3) {
    const v = layout({ leftWidth: LEFT.max }, w);
    assert.equal(v.rightW, 0, 'the right is a drawer below 1280');
    assert.equal(v.effRight, 'closed');
    assert.ok(v.leftW >= LEFT.min, `left ${v.leftW} at ${w}`);
    assert.ok(w - v.leftW >= CENTRE_FLOOR, `centre at ${w}`);
  }
});

test('narrow windows: the drawer is transient and the preferences are untouched', () => {
  const narrow = layout({ leftMode: 'hidden', rightMode: 'docked', leftWidth: 480 }, 375);
  assert.equal(narrow.effLeft, 'closed');
  assert.equal(narrow.effRight, 'closed');
  assert.equal(narrow.leftW, 0);
  assert.equal(narrow.rightW, 0);
  assert.equal(computeLayout({ ...defaults, leftMode: 'hidden', rightMode: 'docked' }, 375, 'left').effLeft, 'drawer');
  assert.equal(computeLayout({ ...defaults, rightMode: 'closed' }, 1024, 'right').effRight, 'drawer');
  // 768–1279: the left docks, the right is a drawer only while asked for.
  const mid = layout({ rightMode: 'docked' }, 1024);
  assert.equal(mid.effLeft, 'expanded');
  assert.equal(mid.effRight, 'closed');
});

test('separators expose the range they can set now (effective max) and clamps keep preferences in range', () => {
  const v = layout({ leftWidth: 480, rightMode: 'docked', rightWidth: RIGHT.max }, 1280);
  assert.deepEqual(v.leftRange, [200, 360]);
  assert.deepEqual(v.rightRange, [280, 560]);
  assert.equal(clampLeftWidth(1000), LEFT.max);
  assert.equal(clampLeftWidth(199.6), 200);
  assert.equal(clampRightWidth(300.4), 300);
  assert.equal(clampRightWidth(10), RIGHT.min);
});

test('total for non-finite inputs: a NaN preference or viewport reads as the default, never a NaN track', () => {
  const nan = computeLayout({ leftMode: 'expanded', leftWidth: NaN, rightMode: 'docked', rightWidth: NaN }, 1440, null);
  assert.equal(nan.leftW, 260);
  assert.equal(nan.rightW, 320);
  assert.equal(gridTracks(nan), '260px minmax(0, 1fr) 320px');
  const nanViewport = layout({}, NaN);
  assert.equal(nanViewport.wideL, false);
  assert.equal(nanViewport.leftW, 0);
  assert.equal(gridTracks(nanViewport), 'minmax(0, 1fr)');
  assert.equal(clampLeftWidth(NaN), LEFT.default);
  assert.equal(clampRightWidth(Infinity), RIGHT.default);
  assert.equal(clampLeftWidth(-Infinity), LEFT.default);
  // Out-of-range preferences clamp into range on read.
  assert.equal(layout({ leftWidth: 10_000 }, 1440).leftW, LEFT.max);
  assert.equal(layout({ leftWidth: -5 }, 1440).leftW, LEFT.min);
  assert.equal(layout({ rightMode: 'docked', rightWidth: 1 }, 1440).rightW, RIGHT.min);
});

test('grid tracks: no track for hidden/closed panels, the rail is 48, the centre is minmax(0, 1fr)', () => {
  assert.equal(gridTracks(layout({}, 1440)), '260px minmax(0, 1fr)');
  assert.equal(gridTracks(layout({ leftMode: 'hidden', rightMode: 'docked' }, 1440)), 'minmax(0, 1fr) 320px');
  assert.equal(gridTracks(layout({ leftMode: 'rail', rightMode: 'docked' }, 1440)), '48px minmax(0, 1fr) 320px');
  assert.equal(gridTracks(layout({}, 375)), 'minmax(0, 1fr)');
});

test('effective tab: the global preference wins; else the session-type default', () => {
  assert.equal(effectiveTab(null, true), 'work');
  assert.equal(effectiveTab(null, false), 'context');
  assert.equal(effectiveTab('context', true), 'context');
  assert.equal(effectiveTab('work', false), 'work');
});
