# Tasks

## 0. Decisions (operator) — D-R1…D-R7 in design.md

- [x] 0.1 Decided (operator, 2026-11-28: "Apply all"): D-R1…D-R7 AS RECOMMENDED —
  scope (ward icons only), triggers (400 ms hover intent; → from the
  focused icon; focus alone = tooltip), content (the expanded block via
  the shared snippet + "Open in sidebar"; empty ward → "Start its warden"
  first), semantics (`aria-haspopup="dialog"`, `role="dialog"`, no
  `aria-expanded`, no trap; Escape dismisses peek + tooltip), transient
  (no store, no save — proven via the page-side stub counters — no
  request to open/close, no motion), placement (right of the icon, hang
  from the top / bottom-anchor under 160 px, no measurement, width
  `LEFT.default`), the code cut (reducer + flyout + snippet). Verify: the
  taken wording recorded here and in design.md ("Decisions — taken").

## 1. Pure rules + the flyout

- [x] 1.1 `app/rail-peek-rules.ts`: `PEEK = { intentMs: 400, graceMs: 120,
  margin: 8, minUsableHeight: 200 (amended at apply) }`; `reduce(state,
  event) → { state, effects }` encoding design.md's table (phases closed /
  intent / open; `overPeek`, `focusInside`; kebab-case effects
  `start-intent`, `cancel-intent`, `start-grace`, `cancel-leave`, `close`,
  `focus-first`, `focus-icon`, `dismiss-tooltip` — the tooltip's rearm
  stays in the tooltip machinery); `peekPlace(iconTop, iconBottom,
  viewportH)` → hang-from-top or bottom-anchored `{ anchor, top?,
  maxHeight }`. Verify: `tests/unit/rail-peek-rules.test.ts` (node
  --test, erasable TS) covers EVERY table row — incl. Escape-while-open
  emits `dismissTooltip`, → in the open phase is idempotent, the grace
  close is blocked by `overPeek` or `focusInside` but not by focus on the
  icon, and a null-relatedTarget focusout is not a close — plus the three
  placement cases; `pnpm test:unit` green.
- [x] 1.2 The shared row snippet: lift `Sidebar.svelte:207–218` into
  `{#snippet wardRow(entry, titled)}` used by the expanded block
  (`titled = true`) and the peek (`titled = false` — no native `title`
  over the flyout). Verify: the expanded block's existing tests
  (`sessions.spec.ts`, the `:154` rail test's `aria-current` child) stay
  green with the markup unchanged.
- [x] 1.3 `app/WardPeek.svelte`: `role="dialog"` + `aria-labelledby` the
  ward title header (with the count) + "Open in sidebar" (for an empty
  ward: "No sessions yet" + "Start its warden" FIRST); rows via the
  snippet; fixed per `place`; rows `overflow-y: auto; overscroll-behavior:
  contain` under a sticky header; the `.rail-tip` surface/border/shadow
  roles, `z-index: 20`; no transitions; rendered inside the ward `<li>`
  after the icon button with a comment on the containing-block reliance;
  `onenter` / `onleave` / `onback` / `onforward` / `onopen` (focus is
  handled on the ward `<li>`), the rows through the `row` snippet. Verify: roles only
  (`tests/unit/no-literal-colours.test.ts`), svelte-check clean, rendered
  for a 3-session ward, a running session and an empty ward in 2.x's spec.

## 2. Sidebar wiring — the table, through the reducer

- [x] 2.1 `Sidebar.svelte` holds the reducer state and performs its
  effects: `tipAttrs` takes an optional ward (its mouse-enter / leave /
  focus / blur dispatch the table's events); ONE shared `cancelLeave()`
  clears the tooltip's `leaveTimer` and the peek's grace (the peek's
  `onenter` calls it — icon → peek trips neither); `tipKey` yields while
  a peek is open; the Escape listener's guard is `!tipKey && !peekWard`
  and the handler performs `close` + `focusIcon` + `dismissTooltip`; the
  rail-drop effect (:115–117) resets phase, timers, `overPeek`,
  `focusInside`, `peekBox`; a `.sessions` scroll re-measures the icon (the
  peek follows it — amended at apply). Verify: `tests/rail-peek.spec.ts` — a 100 ms hover opens nothing
  and leaves the tooltip; a 450 ms hover opens the peek and removes the
  `role=tooltip`; the pointer crossing onto the peek (one
  `mouse.move(…, { steps })`) keeps it open; leaving both closes it;
  Escape on a hover-opened peek closes it and NO tooltip returns while
  the pointer rests on the icon; `page.clock` drives the timing.
- [x] 2.2 The tooltip spec (`workspace-panels.spec.ts:697`) installs
  `page.clock` and steps `clock.runFor(130)` at the three points where it
  already waits for the 120 ms grace (every "pointer left" move steps 130 ms), and never steps
  past the intent delay while the pointer rests on the ward icon.
  Verify: every assertion in that test unchanged and green; the other 28
  untouched and green.
- [x] 2.3 The ward icon's keyboard contract: `aria-haspopup="dialog"` in
  rail mode (no `aria-expanded` — the :163 contract), **→** opens (or
  keeps open) and focuses the first session row / "Start its warden",
  Tab walks the rows and leaving the `<li>` closes, Tab onto the icon
  keeps it open, **←** closes and focuses the icon. Verify: keyboard tests
  for each line; `:154` still asserts no `aria-expanded`.
- [x] 2.4 Actions: a row → `onselect(id)` (active session, peek closed,
  rail still 48 px); "Open in sidebar" and "Start its warden" →
  `onselectWard` (the sidebar expands / the ward opens as the icon does).
  Verify: the active session's `aria-current` and the research textbox;
  `widthIs(…, 260)` after Open in sidebar; the empty-ward path against a
  roster with a session-less ward (the warden POST mocked).
- [x] 2.5 Transience proven where it can fail: across hover-open →
  act → close, `window.__prefPuts === 0 && window.__keepalivePuts === 0`
  (the page-side stub counters, `tests/helpers.ts:30–43` — the context
  route's `puts` is pre-empted by the stub and would prove nothing), and
  no request beyond the mocked base except the action's own; closing on
  ⌘B (expand), ⇧⌘B (hide), a breakpoint crossing into the drawer, and the
  ward leaving the roster. Verify: these in the new spec.

## 3. Accessibility and narrow width

- [x] 3.1 axe on the open peek (both themes, light + dark; a ward with
  and without sessions; a row focused) joins the rail audit (:419
  pattern); at 768 px — the narrowest window that has a rail — the open
  peek fits inside the viewport and adds no horizontal scroll (the 320 /
  200 % reflow cases have no rail: `#left-sidebar` count 0 at :816, :833).
  Verify: axe runs clean; the 768 case in the new spec; the flip cases
  already in 1.1.

## 4. Docs

- [x] 4.1 `docs/architecture/frontend-shell.md`: a "Rail peek" paragraph
  (the one-surface rule, the reducer, the triggers, the contract, the
  transience proof). Verify: the paragraph names the files that exist and
  matches 2.1–2.5.
- [x] 4.2 `frontend/AGENTS.md`: one bullet under the layout rule — rail
  surfaces are transient and one at a time; a hover with focusable content
  is a dialog popup, never a tooltip; the interaction table is a reducer
  under unit test. `docs/product/product-context.md`: the rail sentence
  gains "with a hover peek into a ward's sessions". Verify: both read true
  against the code.

## 5. Final gate (integration only)

- [x] 5.1 `pnpm test` (unit + Playwright incl. `tests/rail-peek.spec.ts`),
  `pnpm check`, zbot-reviewer (sol) over the diff to `/tmp/*.diff` with
  command output supplied; every P0/P1 fixed, P2s dispositioned in
  findings.md (the G1 round of 2026-11-28 is its first entry). Verify:
  the gate rounds recorded in findings.md.
- [x] 5.2 `task verify` with the dev stack stopped (restart after); the
  budget gate at its 32 s line (raised 2026-11-28 — scripts/backend-gates.sh
  ledger). Verify: green, or the exception recorded in signoff.md.

## Workflow follow-up

- `openspec archive rail-peek -y`; audit the synced `desktop-shell`
  requirement/scenario headers (ADDED only: nothing lost); `openspec
  validate --specs`.
- Update `docs/SESSION-HANDOFF.md` (next: the `desktop/` Wails shell
  change). Stage explicitly; push only when the operator says.
