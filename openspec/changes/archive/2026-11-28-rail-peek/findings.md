# Findings — rail-peek

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-28)

Reviewed proposal / design / tasks / the delta against
`Sidebar.svelte`, `layout.svelte.ts`, `session.svelte.ts`, `App.svelte`,
the pinned tests (`workspace-panels.spec.ts:154–197`, `:697–812`),
`tests/helpers.ts` and `frontend/AGENTS.md`. No P0. Three P1 plan
defects, fixed in the plan before apply; every P2 dispositioned.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | Escape on an open hover-peek let the icon's tooltip pop back — `tipKey` (`Sidebar.svelte:65–69`) un-yields with the pointer still on the icon; breaks `:748` | **Fixed in plan**: the table's Escape row emits `dismissTooltip` (the same `dismissed` mark); delta scenario "Escape dismisses the peek" gains the AND |
| 2 | P1 | "The 29 tests stay as written" was a timing bet: the tooltip spec's hover + two `boundingBox()` round-trips (:704–718) can outlive 400 ms; `page.clock` is not a drop-in because the spec needs the 120 ms graces to FIRE (:730, :758, :806) | **Fixed in plan**: option (a) — that spec installs `page.clock` and steps `runFor(130)` at those three points, never past the intent delay on the ward; proposal now says "assertions unchanged" (tasks 2.2) |
| 3 | P1 | The transience proof was vacuous: `tests/helpers.ts:34–46` stubs every preferences PUT inside the page, so the context route's `puts` stays empty even if the shell PUTs on every open | **Fixed in plan**: 2.5 asserts `window.__prefPuts === 0 && window.__keepalivePuts === 0` (the stub's counters, `:30–43`) |
| 4 | P2 | The "extended" window Escape listener was dead while a peek is open (`if (!tipKey) return;`, `:103–104`) | Fixed: guard `!tipKey && !peekWard` |
| 5 | P2 | Requirement and table disagreed on focus-on-icon | Fixed: close on pointer-leave unless `overPeek` or `focusInside`; focus on the icon alone does not hold it; → reopens — in the table and the "Focus leaving" scenario |
| 6 | P2 | → was a no-op in the open phase | Fixed: idempotent (focus the first control) |
| 7 | P2 | Empty ward had "first session row" but no row | Fixed: first focusable control; "Start its warden" first |
| 8 | P2 | Two grace timers for one pointer (icon → peek trips both) | Fixed: one shared `cancelLeave()` |
| 9 | P2 | The rail-drop reset (:115–117) never cleared timers; a late intent could open a peek with a stale rect | Fixed: the reset names phase, timers, `overPeek`, `focusInside`, `peekAt` |
| 10 | P2 | Overscroll chained from the peek into `.sessions` (`:275`), tripping the scroll-close | Fixed: `overscroll-behavior: contain` on the peek's rows; containing-block comment at the render site |
| 11 | P2 | "SAME markup" copied the native `title` (`:212`) — a browser tooltip over the peek | Fixed: the shared snippet renders `title` only in the expanded block |
| 12 | P2 | Escape scenario contradicted itself ("without the pointer or focus moving … focus returns") | Fixed: reworded |
| 13 | P2 | "No request is made" over-broad (Start its warden is a POST; a row activation loads the transcript) | Fixed: "opening, dismissing or closing it makes no request and saves nothing" |
| 14 | P2 | "Passing pointer" could stall between two `mouse.move` calls | Taken as a test note (tasks 2.1: one `mouse.move(…, { steps })` per crossing) |
| 15 | P2 | Budget ledger lost its first entry (20→25) | Fixed: line 1 of the script's ledger |
| 16 | P2 | 30→32 entry: unsourced attribution, runs sorted not ordered, "crept ~1–2 s", "floor" | Fixed: `internal/hook` 1.06 s is MEASURED (per-package run, the package postdates the 28→30 raise); ui-preferences's ~0.2 s cites its signoff; runs in order; "~1–3 s vs 28.2"; "1.035 s with -race"; seven runs 29.1–31.1 s |
| 17 | P2 | Rule 4.3 omitted that the gate runs WITHOUT -race (3.1's race run is unbudgeted) | Fixed in go-rules.md and the script's header — the very misconception behind the handoff's wrong diagnosis |
| 18 | P2 (advisory) | Headroom 1.1 s (now 0.9 s on the day's max) vs the previous raise's 1.8 s, which still failed twice | Recorded in the ledger with the next move (shed fixed cost, not another raise); 32 stays within the operator's sanctioned 1–2 s — 33 is the operator's call |
| 19 | P2 | The table is a state machine — make it the unit under test; share the row markup | Taken: `reduce(state, event)` in `rail-peek-rules.ts` unit-tested row by row; `{#snippet wardRow}` shared by both surfaces |
| 20 | P2 | `peekH` was avoidable state with a one-frame jump | Taken: `peekPlace(iconTop, iconBottom, viewportH)` — hang from the top or bottom-anchor, no measurement |
| 21 | P2 | Reflow risk at 320 / 200 % described an unreachable state (no rail below 768; `:816`, `:833` assert count 0) | Taken: dropped the width cap; 3.1 asserts the 768 px case |

Reviewer questions it could not run itself, answered by the parent with
command output: the per-package timings (`internal/hook` 1.063 s,
`mcpclient` 4.81–5.37 s, `provider` 4.86 s) and `task budget:backend`
after the edit (30.3 / 30.3 / 30.3 / 31.1 / 30.3 s — all OK at 32).

## Implementation notes (apply, 2026-11-28 — operator: "Apply all", D-R1–D-R7 taken as recommended)

The plan was right about the shape and wrong about three details; the
tests (9 new, stepped time) found each one:

| # | What the test showed | Cause | Fix (design.md amended) |
|---|---|---|---|
| 1 | Every test with two wards in the roster: no dialog, focus on `<body>` | the `{#if}` rendering `WardPeek` sat inside the per-ward `{#each}` and checked "a peek is open" but not "**this** ward's" — every `<li>` rendered a flyout, each focused its first row, each focus-out closed the other's | `peekGroup.ward === group.ward` |
| 2 | The flyout's rows were nameless `button`s in Chromium's native a11y tree; `.name` measured 0×0 | the rail's label-hiding rule `.rail .session .meta { display: none }` reached through the `<li>` into the flyout (a DOM descendant of `nav.rail`); so did `.rail .session { justify-content: center; padding }` | `.rail .session:not(:global(.ward-peek) .session)` in both rules |
| 3 | A click on a row timed out; focus on `.peek-start` dropped to `<body>` | the plan closed the peek on a `.sessions` scroll; the browser's own scrollIntoView (focus, Playwright's click) scrolls the flyout's nearest scrollable ANCESTOR — the rail list — and tripped it | the peek follows its icon (`scroll` → re-measure `peekBox`), `focus({ preventScroll: true })`; never closes on scroll |
| 4 | The keyboard test's last step: → with focus on a ROW left focus there | the → handler lived on the icon only | `WardPeek` handles → too (`onforward` → the reducer's idempotent `focus-first`) |
| 5 | "`toBeFocused` fails while the DOM says focused" | Playwright 1.65's check is `activeElement === node && document.hasFocus()` — it was right: focus was on the SECOND row after Tab (see 4) | — |

Harness facts worth keeping (frontend/AGENTS.md): step time with
`page.clock` (install → goto → `pauseAt`), make every "the pointer left"
move step 130 ms itself, and never pause the clock around axe
(`analyze()` runs on page timers). Playwright's role-name lookup of a row
is the fastest way to catch a collapsed/hidden row (accname uses rendered
text). The PUT-counter proof needs (a) the preferences GET mocked (an
unanswered GET means "offline" and the store attempts no saves — by
design), and (b) a baseline taken after the rail toggle's own save: the
toggle is a layout change the daemon remembers, and a research-row
activation docks the right panel (`layout.openRight`) — both legitimate
saves, neither the peek's. After Escape the pointer still rests on the
icon: a re-hover is a leave + an enter (the tooltip's rule, the peek's too).

Verified: `node --test tests/unit/rail-peek-rules.test.ts` 8/8 (whole unit
suite 58/58); `tests/rail-peek.spec.ts` 13/13 after G2; the tooltip spec
passes under the stepped clock with every assertion unchanged;
`pnpm check` 0 errors; `pnpm build` OK; `Sidebar.svelte` 441 lines,
`WardPeek.svelte` 106, `rail-peek-rules.ts` 135.

## G2 — DoD review of the implementation (zbot-reviewer, read-only, 2026-11-28)

No P0. One P1, eleven P2s; all fixed or recorded.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | Moving from the peeked ward's icon to ANOTHER ward's icon kept the first peek open and left the second ward neither tooltip nor peek (`rail-peek-rules.ts` open branch ignored `e.ward`) | **Fixed**: open + another ward's icon + focus not inside → `close` + that ward's `start-intent` (a →-opened peek is held by focus and stays); unit row + the two-ward e2e step (A open → pointer to B → A closes, B's tooltip, B opens) |
| 2 | P2 | Checked task text contradicted the implementation (the scroll-close; `tooltipDismissed`/`rearmTooltip`; focus props) | Fixed: tasks.md wording matches the code |
| 3 | P2 | design.md's placement formula said `viewportH − iconBottom`; the code (right) uses `− iconTop` | Fixed |
| 4 | P2 | The intent cell for pointer-enter said "—"; the code restarts the timer | Fixed: **restartIntent** |
| 5 | P2 | The 768 e2e's "a low icon flips it up" was not exercised — the icon was ~150 px down | **Measured**: the rail's footer block leaves ≈181 px under the lowest visible icon (768×480), so the plan's `minUsableHeight: 160` could NEVER flip (and neither could 180). Set to **200** (recorded as an apply amendment in design.md, the constant's comment and frontend-shell.md); the lowest icon(s) now flip up to the full viewport height; a 9-filler e2e pins the measured geometry (y 249–291 → bottom-anchored at 472) |
| 6 | P2 | The ⌘B branch of the transience test was vacuous; the reset was never asserted | Fixed: hoverOpen before each closer; `toHaveCount(0)` after the rail returns, for ⌘B, ⇧⌘B and the breakpoint |
| 7 | P2 | Untested scenarios: the ward leaving the roster; focus on the icon alone not holding a hover-opened peek | Fixed: two e2e tests (the roster reload via "New Research" with the ward gone from the vault list AND its sessions; `icon.focus()` then pointer leave → closed → → reopens) |
| 8 | P2 | An empty ward's flyout offered two same-purpose actions; docs said "Start its warden comes first" | Fixed: "Open in sidebar" only when the ward has sessions; docs agree |
| 9 | P2 | The rail-drop effect left `peekBox` stale (inert) | Fixed: reset |
| 10 | P2 | → from CLOSED emitted `cancel-leave`, cancelling the TOOLTIP's grace for a pointer that had just left — a stale `hoverKey` would pop the tooltip later | Fixed: → from closed emits `focus-first` only (from intent, `cancel-intent`); unit row |
| 11 | P2 | The diff under review mixed client-conformance's hunks (go-rules, ui-preferences) | Taken: separate commits per change |
| 12 | P2 | The review diff was stale (9 tests) and findings said 9/9 | Fixed: regenerated; 13/13 |

Post-G2: unit 9/9 (whole suite 58/58); `tests/rail-peek.spec.ts` 13/13;
`pnpm check` 0 errors.
