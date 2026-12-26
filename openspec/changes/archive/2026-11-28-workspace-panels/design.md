# Design

> Revised after the adversarial review (findings.md G1): the sizing policy
> is now arithmetic that closes at every breakpoint, the state model is a
> transition table, the right panel's state lives above its view (one shared
> session stream, no second connection), and persistence + hover-peek move
> to their own proposals.

## Context (measured by the research lanes — file:line in findings.md)

Today `App.svelte` owns the layout as component-local booleans
(`leftExpanded`, `rightExpanded`, one `drawer`), rendered as a CSS grid with
fixed tracks (260 / 44 rail / 300 right) and two breakpoints (768 / 1280):
below 768 both panels are modal drawers; 768–1279 the right panel is a
drawer; ≥1280 both dock. Nothing is persisted. Closing the right panel
unmounts the view AND its own SSE timeline (Chat owns another); the
timeline factory's `seen` set grows until close. The rail hides labels and
the ward disclosure while a ward can still report `aria-expanded=true`; a
docked collapse hides/unmounts the focused button with no focus handoff
(the drawers restore); Work/Context tabs have roles but no keyboard
contract; live dots pulse indefinitely (WCAG 2.2.2). Ward selection is not
just layout: `selectWard` expands the ward AND activates its last session
(`session.svelte.ts:225–239`).

Binding specs (lane B): desktop-shell "Independently collapsible workspace
sidebars", "Responsive workspace" (375×812 overlay + focus return),
"Accessible overlays", "Karta product identity" (K in the collapsed rail),
"Daemon-independent local preview" (offline reload writes no browser
storage — untouched here); chat-modes' sidebar grouping and context-panel
content. Platform patterns (web lane): Apple HIG (220–320pt, resizable,
toggle by button + menu command, persist collapsed state); WinUI
NavigationView (`Left`/`LeftCompact`/`LeftMinimal`/`Auto`); VS Code (activity
bar + sidebars + panel; ⌘B / ⌘⌥B / ⌘J; resizable sashes).

## Goals / Non-Goals

Goals: desktop-grade panels that keep every existing e2e contract; one
layout model with explicit transitions; full keyboard parity; the a11y P1
closed; right-panel state that survives close/reopen without a second
network connection. Non-Goals (their own proposals): persistence
(`ui-preferences`, contract-first), the rail hover-peek, Wails chrome,
new navigation content, the drawers' model at narrow widths.

## The layout model — `app/layout.svelte.ts` (runes; app-owned per FSD)

**Preferred** (`$state`, changed only by user action): `left.mode ∈
{expanded, rail, hidden}`, `left.lastShown ∈ {expanded, rail}` (what "show"
restores), `left.width` (200–480, default 260); `right.mode ∈ {docked,
closed}`, `right.width` (280–560, default 320), `right.tab ∈ {work,
context} | null` (null = the session-type default). **Transient**: `drawer
∈ {left, right, null}`, `viewport.w` (ResizeObserver on the workspace root,
in `$effect`; never written back into preferred state).

**Effective** (`$derived`):

```
centre   = 360                                  // the chat's floor
rail     = 48;  sep = 0                          // separators OVERLAY the panel edge (no track)
wideR     = viewport.w >= 1280;  wideL = viewport.w >= 768

effLeft  = !wideL ? 'drawer' : left.mode                       // hidden/rail/expanded
effRight = !wideR ? (right.mode === 'closed' ? 'closed' : 'drawer') : right.mode

// Sizing policy (G1 F1): each panel's EFFECTIVE width is its preference capped by
// what the window can give the centre; when a cap relaxes, the panel returns to
// its preference. Caps account for the other panel's EFFECTIVE width.
leftMax  = wideR ? viewport.w − rightW − centre : viewport.w − centre
rightMax = viewport.w − leftW − centre
leftW    = effLeft === 'expanded' ? clamp(left.width, 200, min(480, leftMax))  : (effLeft === 'rail' ? rail : 0)
rightW   = effRight === 'docked'  ? clamp(right.width, 280, min(560, rightMax)) : 0
```

Worked: at 768 with left pref 480 → leftMax = 408 → 408 wide, centre 360 ✓
(the floor holds at the docking boundary). At 1280 with prefs 480/560:
leftMax = 1280 − 560 − 360 = 360 → left 360 (clamped), rightMax = 1280 −
360 − 360 = 560 → right 560 ✓; collapsing the left to the rail relaxes
leftMax (irrelevant) and rightMax (1280 − 48 − 360 = 872) → right stays at
its preference 560 (never above). Collapsing the left never *grows* the
right beyond its preference; a right clamped by the window returns to its
preference when the left shrinks — that is "preferred wins when it fits",
stated as the rule and tested on both numbers. If even the minimums cannot
fit (window < 200 + 280 + 360 = 840 at ≥1280 — impossible, since 1280 is
the dock threshold; at 768–1279 only the left docks: 200 + 360 = 560 ≤ 768
✓) the drawers take over.

**Transitions** (G1 F2):

| Action (user) | wide (≥1280 / ≥768) | narrow (<1280 right / <768 left) |
|---|---|---|
| Header "Toggle left sidebar" / ⌘B | expanded ↔ rail; from hidden → `lastShown` | <768: drawer left ↔ null (preference untouched) |
| ⇧⌘B | hidden ↔ `lastShown` | <768: drawer left ↔ null |
| Sidebar's "Collapse left sidebar" | expanded → rail | (not rendered in drawers) |
| Rail ward icon | `selectWard(ward)` (the entity expands + activates its last session) AND `left.mode = expanded` | n/a |
| Header "Toggle right sidebar" / ⌘J; panel's "Close right sidebar" | docked ↔ closed | <1280: drawer right ↔ null |
| Opening a research session | `right.mode = docked` if wide (today's behaviour) | drawer right (today) |
| Breakpoint crossing (ResizeObserver) | drawer = null (today's cleanup); preferences untouched | |

`aria-expanded` (boolean) on the header toggles: left = `effLeft === 'expanded'
|| drawer === 'left'`; right = `effRight === 'docked' || drawer === 'right'`.
`aria-controls` keeps today's ids.

## Panels

| Panel | States | Resize | Rail |
|---|---|---|---|
| Left sidebar (`nav` "Workspace navigation") | expanded 200–480 (260) · rail 48 · hidden · drawer | separator overlaid on its trailing edge, expanded only | 48px track, 4px padding, 1px border → 38px inner: a 24px icon box (16px glyph) with the running dot as an OVERLAID badge (no gap) — 24 ≤ 38; labels hidden, explicit `aria-label`s (ward name + session count), tooltips on focus/hover (`@media (hover: hover)` for hover); ward disclosure is truthful: the rail never claims expanded — its ward icon expands the sidebar and opens the ward |
| Right panel (`aside` "Session context") | docked 280–560 (320) · closed · drawer (<1280) | separator overlaid on its leading edge, docked only | — |

**Right-panel state lives above the view** (G1 F3/F4): the session stream
becomes ONE app-composed timeline per active session (the session entity
owns it; Chat and Context are views over it) — today's two factories/two
EventSources become one connection, so closing the panel changes nothing
about the network and reopening loses nothing. The Work tab's selection
and expanded-step keys move to the layout store (`right.tab`, a Set of
expanded keys) — the panel view can keep mounting/unmounting exactly as
today (dock and drawer instances stay separate; the Modal lifecycle is
unchanged). Tab ownership (G1 F7): `right.tab` is the user's global
preference; the effective tab = preference ?? (research → Work, chat →
Context); a session-type change never overrides an explicit preference.
The timeline's `seen` set gets a bound (it already caps the event view at
200; dedupe is keyed by id — keep the last 1000 ids), with a test.

**Hidden left**: the grid drops the track; the header toggle remains.

## Separators — `shared/ui/SplitHandle.svelte`

`role="separator"`, `aria-orientation="vertical"`, `aria-controls` the panel
id, `aria-valuenow/valuemin/valuemax` = the panel width (only when the panel
is expanded/docked — no separator on the rail or a drawer),
`aria-label="Resize left sidebar"` / "Resize right context panel",
`tabindex=0`, a 6px hit area OVERLAID on the panel's inner edge (absolute
positioning inside the panel; it consumes no track width), 1px line → 3px
on hover/focus; pointer capture during drag; keyboard ←/→ ±16 (⇧ ±4),
Home/End = min/max, Enter or double-click = default; `aria-valuenow`
announces; `prefers-reduced-motion` disables the width transition. Touch
drag works.

## Shortcuts (G1 F6) — one window `keydown` handler in `App.svelte`

Exact chords: `B` with Meta (mac) or Ctrl (others), no Shift → left
expanded↔rail; with Shift → hidden↔lastShown; `J` with Meta/Ctrl → right
docked↔closed. Policy: skip if `event.defaultPrevented`, `event.isComposing`,
`event.repeat`, or any open `<dialog>` (the drawers and Settings); skip if
the target is editable (`input`, `textarea`, `contenteditable`) — the
composer's own Enter/Escape handling is untouched (it has no chord
bindings); otherwise `preventDefault()` (Ctrl+J is "downloads" in
browsers). Tooltips on the toggles name the chords (discoverability until
native menus land).

## Focus recovery

Before a docked panel collapses/closes, if focus is inside it, move focus to
the header toggle (after `tick()`). The drawers already restore.

## A11y debt (slice 0)

Live dots → static indicators with `aria-label="working"` (status text rides
the existing polite live regions on completion). Work/Context tabs → APG
tabs (roving tabindex, ←/→ wrap, ids, `aria-selected`, activation follows
focus; the role queries the specs use keep matching). Scrollers get
`overscroll-behavior: contain`; hover-only styles wrapped in
`@media (hover: hover)`.

## Docs to fix in this change (lane B)

`docs/product/product-context.md:94` and
`docs/architecture/frontend-shell.md:43` still say the preview has no SSE
while Chat and Context stream; `frontend/tests/shell.spec.ts:116` asserts an
obsolete heading ("A place for context") instead of the closed panel's
absence — fix the assertion.

## Risks

1. **Breaking the e2e DOM contracts** — mitigated by keeping names/roles
   (findings.md), running the full suite per slice, and adding the missing
   internal-collapse test.
2. **Observer ↔ width feedback loops** — measure the workspace root only,
   clamp in `$derived`, never write measured widths into preferred state.
3. **The shared session stream** changes two consumers' lifetimes — the
   Chat stream used to live with the Chat view; it moves to the session
   entity (alive while the session is active) — covered by a
   collapse-during-stream test and a connection-count test.
4. **Rail truthfulness vs the entity** — `selectWard` keeps doing what it
   does (expand + activate); the rail adds the mode change on top.
5. **Scope creep** — persistence, hover-peek and Wails chrome are separate
   proposals; this change ends at slice 1 + docs + the final gate.

## Decisions — all taken as recommended (operator, 2026-11-28: "I am good with all recommended changes")

- **D-U1** — scope: this change = slices 0–1 (model, a11y, panels,
  shortcuts); persistence → `ui-preferences` (contract-first), hover-peek →
  its own proposal after a soak, Wails chrome → the `desktop/` change.
- **D-U2** — shortcuts: ⌘/Ctrl+B, ⇧⌘/Ctrl+Shift+B, ⌘/Ctrl+J.
- **D-U3** — sizing policy: preference capped by the window, floor 360,
  defaults 260 / 48 / 320, ranges 200–480 / 280–560; collapsing one panel
  never grows the other past its preference.
- **D-U4** — rail: wards only (sessions appear when expanded); a ward icon
  expands + opens; the dot is an overlaid badge.
- **D-U5** — live indicator: static dot.
- **D-U6** — right-panel state above the view: one shared session stream;
  tab preference global; the panel view still unmounts when closed.
- **D-U7** — `aria-expanded` mapping as in the transition table.
