# Proposal

## Why

Karta will ship as a desktop app (the Wails v3 shell is target architecture,
not landed), and its shell still behaves like a fixed web page: the left
sidebar is 260px or a 44px rail, the right panel a fixed 300px or a modal
drawer, nothing is resizable, no widths or modes are remembered, there are no
shortcuts, and collapsing a docked panel strands focus (`App.svelte:15–40`,
`Sidebar.svelte:48,179`, `ContextPanel.svelte:219–231` — research lanes A/B,
2026-11-28). Desktop apps — VS Code, macOS HIG sidebars/inspectors, WinUI's
NavigationView — converge on one model: **a panel is a set of width states
with rules for switching between them** (expanded / icon rail / hidden), user
-resizable with a protected centre, toggleable by button, shortcut and menu,
and remembered. The a11y audit also found one P1 (indefinite blinking live
dots, WCAG 2.2.2) and a tab widget without its keyboard contract.

## What Changes

- **One app-owned layout model** (`app/layout.svelte.ts`, runes): per panel a
  preferred mode and width (`$state`), the effective mode and clamped width
  (`$derived`) from the viewport, and one transient drawer. Preferred ≠
  effective: a small window never overwrites the desktop preference.
- **Left sidebar width states**: expanded (default 260, resizable 200–480),
  icon rail (48px — the current 44 cannot fit a ward icon + its running
  dot), hidden; the rail gets explicit names, focus-accessible tooltips and
  a truthful ward disclosure (a ward icon expands the sidebar).
- **Right panel**: docked (default 320, resizable 280–560) or closed. Its
  state lives above the view: ONE session stream per active session (owned
  by the session entity; Chat and Context are views over it — today's two
  connections become one), the Work tab's selection and expanded steps in
  the layout store; the panel view still mounts/unmounts as today.
- **Sizing policy** (arithmetic that closes at every breakpoint): each
  panel's effective width is its preference capped by what the window can
  give the centre (floor 360); collapsing one panel never grows the other
  past its preference; a capped panel returns to its preference when the
  window allows.
- **Resizable separators** (`shared/ui/SplitHandle.svelte`, overlaid on the
  panel edge — no track width): pointer drag and keyboard (arrows,
  Home/End, Enter/double-click to reset), `role=separator` with
  value/bounds, visible focus, reduced-motion-safe.
- **Shortcuts** (exact chords, `preventDefault` when handled, skipped under
  open dialogs / `defaultPrevented` / composition / repeat): ⌘/Ctrl+B toggles
  the left sidebar (expanded ↔ rail), ⇧⌘/Ctrl+Shift+B hides/shows it,
  ⌘/Ctrl+J toggles the right panel.
- **Focus recovery** when a docked panel collapses or closes: focus moves to
  the header toggle (the drawers already restore).
- **A11y debt cleared**: live dots become static indicators (WCAG 2.2.2),
  the Work/Context tabs get the APG tab contract (roving tabindex, arrows,
  ids), scroll containment and hover-capability guards.
- **Out of scope — their own proposals**: persistence (the desktop-shell
  spec: "reloading … no localStorage, sessionStorage, IndexedDB, or
  cookies"; the constitution: all persistent state under `~/.zbot` → a
  contract-first `ui-preferences` change), the rail hover-peek (after a
  soak), Wails chrome (the `desktop/` change), new navigation content, the
  chat surface, the drawers' narrow-width model.

## Capabilities

### Modified Capabilities
- `desktop-shell`: resizable panels with width states, the centre floor,
  shortcuts and focus recovery (the stale "placeholder" scenario no longer
  names the live context panel).

## Impact

Frontend only: `app/` (the layout store, App, Sidebar, ContextPanel),
`entities/session` (the shared stream), `shared/ui/SplitHandle.svelte`,
docs, tests. No contract change. The e2e DOM/ARIA contracts the specs rely
on (nav "Workspace navigation", the two header toggle names, the
`.wordmark .brand-text` suffix, `complementary` "Session context" absent
when closed, drawer dialog names, tab/tabpanel names, the Sessions
list/ward rows) are kept by design; new tests cover the sizing arithmetic,
resize (pointer + keyboard), clamps, shortcuts (incl. caret/draft and
browser-default suppression), focus, rail states, the single connection,
320px/200%/reduced motion and axe on the new controls. Final gate:
zbot-reviewer (sol + terra), `task verify`, archive.
