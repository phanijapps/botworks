// The workspace layout store (workspace-panels design.md "The layout
// model"). App-owned per FSD: App.svelte is the only composer; Sidebar,
// ContextPanel and the separators read it or receive callbacks.
//
// PREFERRED state ($state, written by user action only — never by the
// viewport): the left sidebar's mode / width / last-shown mode, the right
// panel's mode / width / tab preference / expanded Work steps. TRANSIENT:
// which drawer is open, the measured viewport width. EFFECTIVE ($derived
// over layout-rules.ts): docked-or-drawer-or-closed and the clamped grid
// widths. A small window never overwrites the desktop preference.
import { untrack } from 'svelte';
import {
  LEFT,
  RIGHT,
  clampLeftWidth,
  clampRightWidth,
  computeLayout,
  effectiveTab,
  type Drawer,
  type LayoutView,
  type LeftMode,
  type PanelTab,
  type RightMode,
  type ShownMode,
} from './layout-rules';

export type { Drawer, LeftMode, PanelTab, RightMode, ShownMode } from './layout-rules';
/** The persisted (preferred) layout — the contract's `layout` block, camelCased. */
export type LayoutSnapshot = {
  leftMode: LeftMode; leftWidth: number; leftLastShown: ShownMode;
  rightMode: RightMode; rightWidth: number; rightTab: PanelTab | null;
};

export function createLayout() {
  // Preferred (user action only).
  const left = $state<{ mode: LeftMode; lastShown: ShownMode; width: number }>({
    mode: 'expanded',
    lastShown: 'expanded',
    width: LEFT.default,
  });
  const right = $state<{
    mode: RightMode; width: number; tab: PanelTab | null;
    /** Work steps the user (or the live auto-open) has expanded. */
    expandedSteps: Set<string>;
    /** Live steps already auto-opened once — kept above the view so a remount never re-opens one the user collapsed. */
    autoOpened: Set<string>;
  }>({
    mode: 'closed',
    width: RIGHT.default,
    tab: null, // null = the session-type default (design G1 F7)
    expandedSteps: new Set(),
    autoOpened: new Set(),
  });
  // Transient.
  let drawer = $state<Drawer>(null);
  let viewportW = $state(1440);

  // Effective — pure arithmetic over the preferences and the viewport.
  const view = $derived<LayoutView>(
    computeLayout({ leftMode: left.mode, leftWidth: left.width, rightMode: right.mode, rightWidth: right.width }, viewportW, drawer),
  );

  // Breakpoint crossing (ResizeObserver → setViewport): an open drawer
  // closes (today's cleanup); the preferences are untouched. The key is
  // read inside the effect (tracked); the write is untracked.
  let lastBreakpoints = '';
  $effect(() => {
    const key = `${view.wideL}|${view.wideR}`;
    untrack(() => {
      if (key !== lastBreakpoints) {
        lastBreakpoints = key;
        drawer = null;
      }
    });
  });

  // Fields changed by the user or the app since this store was created —
  // the load's restore() never writes these, whatever their current value
  // (a field returned to its default by a second action is still touched).
  const touched = new Set<keyof LayoutSnapshot>();
  /** Every left-mode change goes through here so lastShown tracks the
   *  last SHOWN mode (what "show" restores). */
  function setLeftMode(mode: LeftMode) {
    if (mode !== 'hidden') left.lastShown = mode;
    left.mode = mode;
    touched.add('leftMode');
    touched.add('leftLastShown');
  }
  function setRightMode(mode: RightMode) {
    right.mode = mode;
    touched.add('rightMode');
  }
  function setRightTab(tab: PanelTab | null) {
    right.tab = tab;
    touched.add('rightTab');
  }

  // --- Transitions (design.md table) -----------------------------------

  /** Header "Toggle left sidebar" / ⌘B: expanded ↔ rail (from hidden →
   *  lastShown); below 768 the drawer opens ↔ closes. */
  function toggleLeft() {
    if (!view.wideL) {
      drawer = drawer === 'left' ? null : 'left';
      return;
    }
    setLeftMode(left.mode === 'expanded' ? 'rail' : left.mode === 'hidden' ? left.lastShown : 'expanded');
  }
  /** ⇧⌘B: hidden ↔ lastShown; below 768 the drawer opens ↔ closes. */
  function toggleLeftHidden() {
    if (!view.wideL) {
      drawer = drawer === 'left' ? null : 'left';
      return;
    }
    setLeftMode(left.mode === 'hidden' ? left.lastShown : 'hidden');
  }
  /** The sidebar's own "Collapse left sidebar" button: expanded → rail. */
  function collapseLeft() {
    setLeftMode('rail');
  }
  /** A rail ward icon: the sidebar expands (the entity opens the ward). */
  function expandLeft() {
    setLeftMode('expanded');
  }
  /** Header "Toggle right sidebar" / ⌘J / the panel's close button:
   *  docked ↔ closed; below 1280 the drawer opens ↔ closes. */
  function toggleRight() {
    if (!view.wideR) {
      drawer = drawer === 'right' ? null : 'right';
      return;
    }
    setRightMode(right.mode === 'docked' ? 'closed' : 'docked');
  }
  /** Opening a research session docks the right panel on wide windows
   *  (today's behaviour); narrow windows leave the drawer to the user. */
  function openRight() {
    if (view.wideR) setRightMode('docked');
  }

  // --- Resizing (separators) ---------------------------------------------

  function setLeftWidth(w: number) {
    left.width = clampLeftWidth(w);
    touched.add('leftWidth');
  }
  function setRightWidth(w: number) {
    right.width = clampRightWidth(w);
    touched.add('rightWidth');
  }
  function resetLeftWidth() {
    setLeftWidth(LEFT.default);
  }
  function resetRightWidth() {
    setRightWidth(RIGHT.default);
  }

  // --- Viewport -----------------------------------------------------------

  /** The workspace root's measured width (ResizeObserver); never written
   *  into the preferred state. */
  function setViewport(w: number) {
    if (Number.isFinite(w) && w > 0 && w !== viewportW) viewportW = Math.round(w);
  }

  // --- Persistence (ui-preferences) -----------------------------------
  // The PREFERRED state is what the daemon remembers; the measured
  // viewport and the derived widths never leave the store.
  const snapshot = $derived.by<LayoutSnapshot>(() => ({
    leftMode: left.mode, leftWidth: left.width, leftLastShown: left.lastShown,
    rightMode: right.mode, rightWidth: right.width, rightTab: right.tab,
  }));
  /** The stored fields over this store's defaults (a full snapshot). */
  function normalized(stored: Partial<LayoutSnapshot> | undefined): LayoutSnapshot {
    return {
      leftMode: stored?.leftMode ?? 'expanded',
      leftWidth: typeof stored?.leftWidth === 'number' ? clampLeftWidth(stored.leftWidth) : LEFT.default,
      leftLastShown: stored?.leftLastShown ?? 'expanded',
      rightMode: stored?.rightMode ?? 'closed',
      rightWidth: typeof stored?.rightWidth === 'number' ? clampRightWidth(stored.rightWidth) : RIGHT.default,
      rightTab: stored?.rightTab ?? null,
    };
  }
  /** Apply stored preferences ONCE at start. Only UNTOUCHED fields: one
   *  the user (or the app — a research session docking the right panel)
   *  already changed keeps its current value, even if a second action
   *  returned it to the default. The writes here are the store's own
   *  setters minus the touched mark, so restoring never counts as a touch. */
  function restore(stored: Partial<LayoutSnapshot> | undefined): void {
    const want = normalized(stored);
    if (!touched.has('leftMode')) {
      left.mode = want.leftMode;
      if (!touched.has('leftLastShown')) left.lastShown = want.leftLastShown;
    }
    if (!touched.has('leftWidth')) left.width = want.leftWidth;
    if (!touched.has('rightMode')) right.mode = want.rightMode;
    if (!touched.has('rightWidth')) right.width = want.rightWidth;
    if (!touched.has('rightTab')) right.tab = want.rightTab;
  }

  return {
    left,
    right,
    get snapshot() { return snapshot; },
    normalized,
    restore,
    get view() {
      return view;
    },
    get drawer() {
      return drawer;
    },
    set drawer(value: Drawer) {
      drawer = value;
    },
    /** aria-expanded on the header toggles (D-U7): expanded or drawer-open. */
    get leftExpanded() {
      return view.effLeft === 'expanded' || drawer === 'left';
    },
    get rightExpanded() {
      return view.effRight === 'docked' || drawer === 'right';
    },
    toggleLeft,
    toggleLeftHidden,
    collapseLeft,
    expandLeft,
    setRightMode,
    setRightTab,
    toggleRight,
    openRight,
    setLeftWidth,
    setRightWidth,
    resetLeftWidth,
    resetRightWidth,
    setViewport,
    /** The right panel's effective tab: preference ?? session-type default. */
    tabFor(isResearch: boolean): PanelTab {
      return effectiveTab(right.tab, isResearch);
    },
  };
}

export type Layout = ReturnType<typeof createLayout>;
