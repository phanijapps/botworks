# Design

> Planning artifact. Amended at implementation (2026-11-28, "Apply all"):
> a scroll of the rail list RE-ANCHORS the peek instead of closing it (the
> close killed it under the browser's own focus/click scrollIntoView — the
> flyout is a DOM child of the scrolling list, for Tab order), with
> `preventScroll` on its programmatic focus; → is handled on the flyout too
> (a row-focused → re-focuses the first row); the rail's label-hiding CSS
> stops at the flyout's edge (it reached through the <li> and left the rows
> 0×0 — nameless in Chromium's a11y tree); the flyout renders only in the
> peeked ward's <li>. Revised after the adversarial review (G1, 2026-11-28,
> zbot-reviewer): the Escape row dismisses the icon's tooltip too, the
> Escape listener is alive while a peek is open, → is idempotent, the
> interaction table is a pure reducer under unit test, the row markup is a
> shared snippet, the transience proof reads the page-side stub counters,
> and the tooltip spec's time is stepped with `page.clock`.
> Decisions D-R1–D-R7 were RECOMMENDED and are TAKEN as recommended
> (operator, 2026-11-28: "Apply all").

## Context (measured — file:line)

**The rail today** (`frontend/src/app/Sidebar.svelte`): ward icons only
(D-U4), 48 px track. Each icon is a `.session.ward-row` button named by
`railName(group)` — "`<ward>` — N session(s)`" or "`<ward>` — start its
warden" — with `aria-expanded` deliberately absent in rail mode (:182;
it never claims to be expanded) and `title` absent (:185; the tooltip
names it). Activating it calls `onselectWard(group.ward)` (:184) →
`App.svelte:108` → `showWard` (`App.svelte:90–97`) →
`sessions.selectWard` (`session.svelte.ts:300–316`: sets `expandedWard`,
activates `latestId`, or `ensureWarden`s when the ward has no sessions —
a POST) + `layout.expandLeft()` (`layout.svelte.ts:116–118` → preferred
`left.mode = 'expanded'`, which `ui-preferences` saves).

**One transient surface exists**: the text tooltip (:42–124, rendered
:256–266, styled :321–323). ONE fixed-position `<span role="tooltip">`
outside the scrolling list; shown for the hovered control (mouse only —
`pointerType === 'mouse'`, :121) OR the focused one (tracked separately:
`hoverKey` / `focusKey`); `tipKey` (:65–69) returns the hovered key
unless `dismissed` holds it, else the focused one. The pointer leaving
starts a 120 ms grace (`leaveTip`, :89–96) that the tooltip's own
`onpointerenter` cancels (:263); Escape — a window listener mounted only
while `tipKey` is set (:103–112) — adds the shown key to `dismissed`,
which `rearm` clears on re-enter / blur (:85, :99). Everything is dropped
when the rail goes away (:115–117). `tipAttrs(key, text)` (:119–128)
spreads the handlers onto each rail control. Pinned by
`tests/workspace-panels.spec.ts:697` (tooltips — it hovers the ward icon
at :704 and runs two `boundingBox()` round-trips before the pointer
leaves at :718), `:154` (the rail: 48 px, no `aria-expanded`, a ward icon
expands + opens), `:419` (axe on the rail per theme).

**The data is already there**: `WardGroup = { ward, title, sessions:
{ session, isWarden }[], latestId }` (`session.svelte.ts:25–32`), part of
`sessions.groups` the roster loads. The expanded sidebar's ward block
(`Sidebar.svelte:203–227`) renders those sessions as `.session.child`
buttons — name = "Warden" / title / id prefix, sub = "`● working`" or the
time hint, `aria-current` on the active one, a native `title` (:212).
The peek needs no new data and no request to open.

**Patterns** (web lane, 2026-11-28): the APG tooltip pattern is explicit
that "tooltip widgets do not receive focus" — a hover with focusable
content is a different widget, a non-modal popup; WCAG 1.4.13 (Content on
hover or focus) requires dismissible / hoverable / persistent. HTML
interest invokers (`interestfor` → `popover`) ship in Chrome 149 only
(Firefox, WebKit: none) — not usable across the Wails WebViews
(WebKitGTK, WKWebView, WebView2). IDE hovers open after an intent delay
(VS Code's `workbench.hover.delay` defaults to 500 ms); browser tab hover
cards and GitHub hover cards are previews of the destination, never a
second navigation.

## Goals / Non-Goals

**Goals:** act on a ward's sessions without leaving the rail; the peek is
the expanded block (the same snippet), not a new design; keyboard parity
by an explicit key; WCAG 1.4.13 proven; zero effect on what the daemon
remembers — proven through the page-side stub counters; the 29
workspace-panels tests pass with their assertions unchanged.
**Non-Goals:** a pinned or resizable peek; session actions beyond
activation; peeks on footer rows or the right panel; a new store; motion.

## The interaction model — ONE transient surface per control

The peek is a second kind of rail surface beside the tooltip, governed by
the same rule the tooltip already follows: at most one shown, for the
control it describes, dropped when the rail goes away. While a peek is
open `tipKey` yields (:65–69 gets a `peekWard` guard first) and the
window Escape listener stays mounted (its guard becomes
`if (!tipKey && !peekWard) return;` — otherwise a hover-opened peek with
focus in the composer, the state at `:744`, has no Escape at all).

**The table is a pure reducer**, `reduce(state, event) → { state, effects }`
in `app/rail-peek-rules.ts`, unit-tested row by row under `node --test`
(the `layout-rules.ts` pattern). State: `phase ∈ {closed, intent, open}`,
`overPeek`, `focusInside`, `tooltipDismissed`. Effects are what
`Sidebar.svelte` performs: `startIntent | cancelIntent | startGrace |
cancelLeave | close | focusIcon | dismissTooltip | rearmTooltip`.
Side effects (timers, DOM focus) stay in the component; decisions do not.

| Event | closed | intent | open |
|---|---|---|---|
| mouse pointer enters the icon | show tooltip; **startIntent** (400 ms) | **restartIntent** | same ward: stays (**cancelLeave**); ANOTHER ward's icon while focus is not inside: **close** + that ward's **startIntent** (a →-opened peek is held by focus and stays) |
| pointer leaves the icon | tooltip grace, as today | **cancelIntent** | **startGrace** (120 ms) |
| pointer enters the peek | — | — | `overPeek = true`; **cancelLeave** (one shared cancel — the tooltip's `leaveTimer` AND the peek's grace, so icon → peek never trips either) |
| pointer leaves the peek | — | — | `overPeek = false`; **startGrace** |
| grace elapses | — | — | **close** unless `overPeek` or `focusInside`; no focus move. Focus on the ICON alone does not hold it open (a hover-opened peek is hover's; → reopens it) |
| **→** on the focused icon | **open**; focus the first focusable control (the first session row; for an empty ward "Start its warden") | **open**; same | focus the first control (idempotent) |
| **←** inside the peek | — | — | **close**; **focusIcon** |
| **Escape** (window listener) | dismiss tooltip, as today | **cancelIntent**; dismiss tooltip | **close**; **focusIcon** if `focusInside`; **dismissTooltip** for the icon (the same `dismissed` mark — with the pointer still on the icon an un-yielded `tipKey` would pop the tooltip back; `rearm` clears it on the next enter/blur) |
| focusout of the ward `<li>`, relatedTarget outside it | — | **cancelIntent** | **close**; no focus move. `relatedTarget === null` is NOT a close (risk 2) |
| focusin inside the peek | — | — | `focusInside = true` |
| focusin on the icon | — | — | `focusInside = false` (the peek stays) |
| activation inside (row / Open in sidebar / Start its warden) | — | — | **close**; the action's own focus move stands |
| rail → not rail; a drawer opens; the ward leaves the roster | — | **cancelIntent** | **close** |
| `.sessions` scrolls | — | — | re-measure the icon: the peek FOLLOWS it (never closes — a focus/click scrollIntoView must not kill it under the user) |
| another control's tooltip shows | as today | **cancelIntent** | **close**, then that tooltip |

The rail-drop effect (:115–117) resets ALL of it: `intent`, `grace`,
`phase`, `overPeek`, `focusInside`, `peekAt` — a pending intent firing
after `rail` went false would otherwise open a peek with a stale rect the
next time the rail returns.

Constants: `PEEK = { intentMs: 400, graceMs: 120, margin: 8,
minUsableHeight: 200 }`. **Placement needs no measurement**: `peekPlace(
iconTop, iconBottom, viewportH)` → when `viewportH − iconBottom − margin
≥ minUsableHeight` the peek hangs from the icon's top (`top = iconTop`,
`maxHeight = viewportH − iconTop − margin`); otherwise it is
bottom-anchored (`bottom = margin`, `maxHeight = calc(100dvh − 2·margin)`)
— no first-frame jump. (Amended at apply: the plan's 160 was below the
geometry — the rail's footer block leaves ≈181 px under the lowest visible
icon, measured at 768×480 — so the flip never happened; 200 flips the
lowest icon(s) up to the full viewport height.) Width = `LEFT.default`
(260): the rail exists only at ≥ `LEFT.dockAt` = 768 CSS px, so it always
fits.

## The component cut

- **`app/rail-peek-rules.ts`** — `PEEK`, `reduce` (the table), `peekPlace`.
  Pure TS, erasable syntax, unit-tested under `pnpm test:unit`.
- **`app/WardPeek.svelte`** — the flyout. Props: `group: WardGroup`,
  `title`, `count`, `entries`, `place`, `left`, `row` (the snippet),
  `openedByKey`, `onopen()`, `onenter()`, `onleave()`, `onback()`,
  `onforward()`; it exports `focusFirst()` (`preventScroll` — the flyout
  lives inside the scrolling list for Tab order); focusin/out are handled
  on the ward `<li>` (they bubble). A header
  (`<h3 id="peek-title">` with `group.title` and the count; an "Open in
  sidebar" button, shown only when the ward HAS sessions — an empty
  ward's one action is "Start its warden"), then the rows through the
  shared snippet (below), or "No sessions yet" + "Start its warden".
  `role="dialog"`, `aria-labelledby="peek-title"`,
  never `aria-modal`. `position: fixed` per `place`; the rows scroll
  (`overflow-y: auto; overscroll-behavior: contain` — a wheel at the
  peek's end must not chain into `.sessions`) under a sticky header. Surface and border roles =
  the `.rail-tip` set (`--ds-color-surface` / `--ds-color-border` /
  `--ds-shadow-tooltip`, :322); `z-index: 20` (the tooltip's — they
  never coexist). Rendered INSIDE the ward `<li>` right after the icon
  button — the slot the expanded children use — so DOM order makes Tab
  from the icon enter the peek; a comment at the render site records
  that `position: fixed` there relies on no ancestor creating a
  containing block (the reason the tooltip was moved out of the list).
- **The shared row snippet** — `{#snippet wardRow(entry, titled)}` lifts
  `Sidebar.svelte:207–218` (`.session.child`, `.name` / `.sub`, the
  "`● working`" text, `aria-current`) and is used by BOTH the expanded
  block and the peek, so "exactly as the expanded sidebar lists them"
  holds by construction. `title` renders only in the expanded block
  (`titled`): a native title over the peek would draw a second,
  browser-drawn tooltip.
- **`Sidebar.svelte`** — wiring only: `tipAttrs` grows an optional ward
  argument (its mouse-enter also dispatches the reducer's enter event;
  leave likewise); the ward button gets `onkeydown` (→) and, in rail
  mode, `aria-haspopup="dialog"` (static — no `aria-expanded`, the :163
  contract stands); the ward `<li>` gets `onfocusout` / `onfocusin`; the
  Escape listener's guard closes an open peek first and dismisses the
  icon's tooltip with it; one shared `cancelLeave()` clears the
  tooltip's `leaveTimer` and the peek's grace; the rail-drop effect
  resets the reducer state; a `scroll` listener on `.sessions` re-measures
  the icon (`peekBox` — the peek follows it); the rail's label-hiding and
  centring rules exclude the flyout's rows
  (`.rail .session:not(:global(.ward-peek) .session)`); the flyout renders
  only in the peeked ward's `<li>` (`peekGroup.ward === group.ward`).
  441 lines at apply — under the 500-LOC budget; a store extraction is a
  follow-up only if that changes.

## The keyboard and screen-reader contract

Focus alone shows the **tooltip** (name + count) — a peek on focus would
flash on every Tab through the rail, and the APG shows tooltips on focus
precisely because they are not interactive. **→** is the explicit key:
open + focus the first focusable control (the first session row; Shift+Tab
reaches the header action). Tab walks the rows and, leaving the peek and
the icon, closes it (no trap — non-modal); Tab back onto the icon keeps it
open (→ then re-focuses its first control). **←** or **Escape** close and
return focus to the icon when focus was inside. The icon says "…, button,
has popup dialog"; the peek says its name (ward title). While the peek is
open the icon carries no `aria-describedby` (one surface).

## Risks / Trade-offs

1. **[Tooltip then peek: a visible swap]** → the tooltip is the ward's
   name; the peek's header repeats it at the same left edge — a replace,
   not a flash. Alternative: delay the tooltip too (rejected: it slows
   the footer rows, which have no peek).
2. **[A click on a row must survive its own focusout]** — on WKWebView
   (the Wails macOS shell) buttons do not take focus on click, so
   `focusout` carries `relatedTarget === null` before `click`; a
   synchronous close would unmount the button before its `click` fires →
   the reducer ignores a null relatedTarget (the grace timer still closes
   after a pointer leave). Chromium (the test engine) always focuses
   buttons, so this is enforced by a reducer unit case, not by Playwright.
3. **[The list scrolls under an open peek]** → the peek follows its icon
   (`scroll` → re-measure; `preventScroll` on programmatic focus — at
   apply, closing on scroll killed it under focus/click scrollIntoView);
   the icon moving away from the pointer also fires pointerleave; the
   peek's own scroll container contains its overscroll so scrolling the
   peek never scrolls the rail.
4. **[The tooltip spec hovers the ward icon (:704–718) and may outlive
   400 ms]** → decided (a): that spec installs `page.clock` and steps time
   explicitly — `clock.runFor(130)` at the three points where it already
   waits for the 120 ms grace to settle (:730, :758, :806), and never
   steps past the intent delay while the pointer rests on the ward — so
   no peek opens under it and every assertion is unchanged. Alternative
   (b), real timers with the race accepted, is rejected: a flaky spec is
   a skipped spec. Playwright ^1.58 has `page.clock`.
5. **[Narrow windows]** → no rail below 768 (`LEFT.dockAt`), so the
   peek's only narrow case is the 768 px window itself, where a 260 px
   flyout beside a 48 px rail leaves 460 px of centre: covered by a
   "fits inside the viewport, no horizontal scroll" assertion at 768.
6. **[A ward with many sessions]** → internal scroll under a sticky
   header; `peekPlace` bottom-anchors when fewer than 160 px remain below
   the icon.
7. **[Scope creep]** — pinning, resizing, row actions, footer peeks are
   their own proposals; this change ends at the peek + docs + the gate.

## Decisions — all taken as recommended (operator, 2026-11-28: "Apply all")

- **D-R1 Scope**: ward icons only; footer rows and New Research keep the
  text tooltip.
- **D-R2 Triggers**: mouse hover after a 400 ms intent delay; **→** from
  the focused icon; focus alone = tooltip only. Alternatives: dwell-open
  on focus (rejected: a flash on every Tab; the APG's focus-shown
  tooltips are non-interactive by definition); `interestfor` (rejected:
  Chrome-only, a second code path for the Wails WebViews).
- **D-R3 Content**: the expanded block through the same snippet (warden +
  sessions, the same names and "`● working`" text) + "Open in sidebar";
  an empty ward offers "Start its warden" first (= the icon's action,
  `selectWard` ensures it — the one action that is a request).
- **D-R4 Semantics**: `aria-haspopup="dialog"` on the icon (rail mode),
  `role="dialog"` + `aria-labelledby` on the peek, no `aria-expanded`,
  no focus trap, no `aria-modal`; the tooltip yields while open and
  Escape dismisses it with the peek.
- **D-R5 Transient**: no store, no save, no request to open/close —
  proven by the page-side stub counters `window.__prefPuts === 0 &&
  window.__keepalivePuts === 0` (`tests/helpers.ts:30–43`; the context
  route's `puts` is pre-empted by the stub and would prove nothing); no
  motion (2.3.3 moot).
- **D-R6 Placement**: right of the icon (`icon.right + 8`, the tooltip's
  x); hangs from the icon's top, bottom-anchored under 160 px of room —
  no measurement, no jump; width `LEFT.default`; the `.rail-tip`
  surface roles; `z-index: 20`.
- **D-R7 Code cut**: `rail-peek-rules.ts` (constants, the reducer,
  `peekPlace`) + `WardPeek.svelte` + the shared row snippet + Sidebar
  wiring; no new store; `Sidebar.svelte` stays under 500 LOC.

## Migration Plan

Frontend only, additive, behind no flag: the rail behaves as before
unless the user hovers ≥ 400 ms or presses →. Rollback = revert the
commit; nothing persisted, nothing in the contract.
