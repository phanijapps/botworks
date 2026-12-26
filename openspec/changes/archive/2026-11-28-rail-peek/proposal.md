# Proposal

## Why

The 48px ward rail (workspace-panels D-U4) trades labels for width, and it
is honest about the trade: a ward icon is named by its ward and session
count, and activating it expands the sidebar AND opens the ward. But the
rail gives no way to **see what is in a ward, or pick one of its sessions,
without giving up the rail**: the only path from "stock-analysis — 3
sessions" to the second of those sessions is icon → the sidebar grows to
260px → the ward opens its last-executed session → click the one you
wanted (`Sidebar.svelte:177–190`; `session.svelte.ts:300–316`). Every
desktop shell with an icon rail closes that gap with a peek — IntelliJ's
tool windows peek on hover, Windows' taskbar thumbnails, browser tab hover
cards, GitHub hover cards — and the web lane's rule for all of them is
the same: the peek is a transient preview of the expanded content, not a
second navigation. This is the hover-peek workspace-panels split out
"after a soak on slice 1" (design.md D-U1, tasks.md "Follow-up
proposals"); the 2026-11-28 handoff schedules it now, after the
ui-preferences session ran slice 1 through its 29 Playwright tests and
the live shell screenshots.

## What Changes

- **A ward peek from the rail**: a non-modal flyout beside the rail,
  opened by **pointer hover after an intent delay** (a pointer passing down
  the rail opens nothing) or by an **explicit key from the focused icon**
  (→). It shows the expanded sidebar's own ward block — the warden and
  each session with its title, time hint and static working indicator —
  and nothing else.
- **Act without expanding**: a session row in the peek activates that
  session and the rail stays a rail; "Open in sidebar" does what the icon
  does today (expand + open the ward). A ward with no sessions says so
  and offers the icon's own action (start its warden).
- **Transient by construction**: the peek is layout-neutral — it never
  changes the preferred layout (so the daemon's `ui.yaml` is never
  written), makes no request to open or close (it renders the roster the
  entity already holds), and closes on pointer leave, Escape, focus
  leaving, activation,
  any layout change (expand / hide / breakpoint into a drawer) or the
  ward leaving the roster.
- **Keyboard and screen-reader contract** (APG: a hover with focusable
  content is a non-modal dialog popup, never a tooltip): the icon keeps
  its name tooltip on focus — tabbing through the rail stays quiet — and
  carries `aria-haspopup="dialog"`; → opens the peek and moves focus to
  its first session row; Tab walks the peek and, leaving it, closes it; ← or
  Escape close it and return focus to the icon; no focus trap. While the
  peek is open the icon's text tooltip yields (ONE transient surface per
  control) and Escape dismisses both. WCAG 1.4.13 (dismissible, hoverable, persistent) is tested;
  no motion, so 2.3.3 is moot.
- **Unchanged on purpose** (D-U4 stands): click, tap, Enter and Space on
  the icon still expand the sidebar and open the ward; the footer rows
  and New Research keep their text tooltips; the drawers' model at narrow
  widths is untouched (no rail, no peek).
- **Out of scope**: peeking from the footer rows; a pinned/resizable
  peek; session actions inside the peek (rename, delete); hover peeks on
  the right panel's tabs; Wails chrome (the `desktop/` change).

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `desktop-shell`: a new requirement — the rail peeks into a ward
  (open by hover-intent or key, dismissible/hoverable/persistent, act
  without expanding, transient). The existing rail scenarios ("Width
  states with rules", the rail's truthful disclosure, the tooltips) are
  unchanged — the peek is additive.

## Impact

Frontend only; no contract change, no daemon code. `app/Sidebar.svelte`
(the ward row's triggers; the tooltip machinery yields to the peek), a new
`app/WardPeek.svelte` (the flyout's content, through the same row
snippet as the expanded block), and `app/rail-peek-rules.ts` (pure TS:
the constants, the interaction table as a reducer, the placement —
unit-tested under `node --test`). Docs: `docs/architecture/
frontend-shell.md` (the shell), `frontend/AGENTS.md` (the one-surface
rule), `docs/product/product-context.md` (the rail sentence). Tests: a new
`tests/rail-peek.spec.ts` (~10 Playwright tests with the hermetic
preferences daemon, proving zero saves through its page-side stub
counters); the 29 workspace-panels tests pass with their assertions
unchanged (the tooltip spec steps time with `page.clock`). Final gate:
zbot-reviewer (sol),
`task verify` with the dev stack stopped, archive + scenario audit.
