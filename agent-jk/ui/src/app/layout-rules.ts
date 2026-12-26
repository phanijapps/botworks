// The workspace layout's ARITHMETIC (workspace-panels design.md "The
// layout model" + "Sizing policy"). Pure functions and constants only —
// no runes, no DOM — so the worked numbers in the design are unit-tested
// in tests/unit/layout-rules.test.ts. The runes store (layout.svelte.ts)
// calls computeLayout() from a $derived and never writes a measured
// width back into the preferred state.

/** Left sidebar width states the user can prefer. */
export type LeftMode = 'expanded' | 'rail' | 'hidden';
/** Right panel width states. */
export type RightMode = 'docked' | 'closed';
/** What "show" restores after hidden: the last shown left mode. */
export type ShownMode = 'expanded' | 'rail';
/** Which panel is open as a transient overlay drawer (narrow windows). */
export type Drawer = 'left' | 'right' | null;
/** The right panel's tabs. */
export type PanelTab = 'work' | 'context' | 'outputs';

export const CENTRE_FLOOR = 360;
export const RAIL_WIDTH = 67;
export const LEFT = { min: 200, max: 480, default: 205, dockAt: 801 } as const;
export const RIGHT = { min: 220, max: 560, default: 265, dockAt: 801 } as const;

export const PANEL_TABS: readonly PanelTab[] = ['outputs', 'work'];

export function clamp(n: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, n));
}

export type LayoutPrefs = {
  leftMode: LeftMode;
  leftWidth: number;
  rightMode: RightMode;
  rightWidth: number;
};

export type LayoutView = {
  /** Breakpoints: the left docks at 768, the right at 1280. */
  wideL: boolean;
  wideR: boolean;
  /** Effective left state: the preference when docked, else drawer/closed. */
  effLeft: LeftMode | 'drawer' | 'closed';
  effRight: RightMode | 'drawer' | 'closed';
  /** The window's cap on each docked panel (the centre keeps its floor). */
  leftMax: number;
  rightMax: number;
  /** The grid tracks: 0 when the panel takes no track (rail = 48). */
  leftW: number;
  rightW: number;
  /** The range a separator can set NOW (min .. effective max). */
  leftRange: [number, number];
  rightRange: [number, number];
};

/**
 * Effective widths from the preferences and the viewport width.
 *
 * Sizing policy (G1 F1): each docked panel's width is its preference
 * capped by what the window can give the centre (floor 360), accounting
 * for the OTHER panel's effective width; collapsing a panel never grows
 * the other past its preference; a capped panel returns to its
 * preference once the window or the other panel allows it.
 *
 * Precedence: the right panel takes its preference first, the left is
 * capped against it (design worked numbers: 1280 with 480/560 → left
 * 360, right 560); the right is then capped against the left's EFFECTIVE
 * width — which, by construction, never binds below its preference at
 * or above the docking threshold.
 */
/** Total for every input: a non-finite preference or viewport reads as its default. */
function finite(n: number, fallback: number): number {
  return Number.isFinite(n) ? n : fallback;
}

export function computeLayout(p: LayoutPrefs, viewportW: number, drawer: Drawer, viewportH = Infinity): LayoutView {
  const w = finite(viewportW, 0);
  const shortWindow = w <= 1000 && viewportH <= 500;
  const wideL = w >= LEFT.dockAt && !shortWindow;
  const wideR = w >= RIGHT.dockAt && !shortWindow;
  const effLeft: LayoutView['effLeft'] = !wideL ? (drawer === 'left' ? 'drawer' : 'closed') : p.leftMode;
  const effRight: LayoutView['effRight'] = !wideR ? (drawer === 'right' ? 'drawer' : 'closed') : p.rightMode;

  const rightDocked = effRight === 'docked';
  const compact = w <= 1000;
  const rightWant = compact ? RIGHT.min : clamp(finite(p.rightWidth, RIGHT.default), RIGHT.min, RIGHT.max);

  const leftMax = w - (wideR && rightDocked ? rightWant : 0) - CENTRE_FLOOR;
  const leftW = effLeft === 'expanded' ? compact ? 160 : clamp(finite(p.leftWidth, LEFT.default), LEFT.min, Math.min(LEFT.max, leftMax)) : effLeft === 'rail' ? compact ? 60 : RAIL_WIDTH : 0;


  const rightMax = w - leftW - CENTRE_FLOOR;
  const rightW = rightDocked ? clamp(rightWant, RIGHT.min, Math.min(RIGHT.max, rightMax)) : 0;

  return {
    wideL,
    wideR,
    effLeft,
    effRight,
    leftMax,
    rightMax,
    leftW,
    rightW,
    leftRange: compact ? [160,160] : [LEFT.min, Math.max(LEFT.min, Math.min(LEFT.max, leftMax))],
    rightRange: compact ? [RIGHT.min, RIGHT.min] : [RIGHT.min, Math.max(RIGHT.min, Math.min(RIGHT.max, rightMax))],
  };
}

/** Keep a user-set width inside the panel's range (the preference); a
 *  non-finite input (a separator reporting NaN) leaves the default. */
export function clampLeftWidth(w: number): number {
  return Number.isFinite(w) ? clamp(Math.round(w), LEFT.min, LEFT.max) : LEFT.default;
}
export function clampRightWidth(w: number): number {
  return Number.isFinite(w) ? clamp(Math.round(w), RIGHT.min, RIGHT.max) : RIGHT.default;
}

/** The CSS grid track list for the effective widths. */
export function gridTracks(v: LayoutView): string {
  const tracks: string[] = [];
  if (v.leftW > 0) tracks.push(`${v.leftW}px`);
  tracks.push('minmax(0, 1fr)');
  if (v.rightW > 0) tracks.push(`${v.rightW}px`);
  return tracks.join(' ');
}

/** The effective tab: the user's global preference, else the session-type default. */
export function effectiveTab(preference: PanelTab | null, _isResearch: boolean): PanelTab {
  return preference === 'work' ? 'work' : 'outputs';
}

