# Tasks

## 0. Decisions (operator) — D-U1…D-U7 in design.md

- [x] 0.1 Decided (operator, 2026-11-28): all of D-U1…D-U7 as recommended —
  scope = slices 0–1 + closure (persistence → `ui-preferences`, hover-peek →
  `rail-peek`, Wails → the `desktop/` change); ⌘/Ctrl+B, ⇧⌘/Ctrl+Shift+B,
  ⌘/Ctrl+J; the per-panel sizing policy (floor 360; 260/48/320;
  200–480 / 280–560; never grow past preference); rail = wards, ward icon
  expands + opens, overlaid dot badge; static live dot; one shared session
  stream, global tab preference, the panel view still unmounts; the
  `aria-expanded` mapping of the transition table.

## 1. Slice 0 — layout model + a11y debt (small visible changes only)

- [x] 1.1 `app/layout.svelte.ts` (runes): preferred mode/width/tab per panel,
  the transient drawer, the measured viewport, the effective rules and the
  transition table (design.md); `App.svelte` consumes it; DOM contracts
  unchanged. Verify: a unit test of the derived rules on the worked numbers
  (768 with left 480 → 408; 1280 with 480/560 → 360/560; rail never grows
  the right past its preference); shell/branding/sessions specs green.
- [x] 1.2 A11y: static live indicators (WCAG 2.2.2); Work/Context tabs get
  the APG contract; `overscroll-behavior` + hover guards; the rail's ward
  disclosure is truthful (rail 48, 24px icon box, overlaid dot badge);
  explicit rail names. Verify: axe on rails/drawers/separators; keyboard
  tab-nav test; the internal "Collapse left sidebar" button covered.
- [x] 1.3 Focus recovery on docked collapse/close (both panels). Verify: a
  focus-after-collapse spec per panel.
- [x] 1.4 The session stream moves above the views: ONE timeline per active
  session owned by the session entity; Chat and Context consume it; `seen`
  bounded; the Work tab's selection/expanded keys in the layout store.
  Verify: connection-count test; collapse-during-stream test; the effective
  tab rule (preference ?? session default).
- [x] 1.5 Docs: product-context / frontend-shell SSE wording;
  `shell.spec.ts:116` asserts the closed panel's absence. Phase gate
  (gpt-6.1-sol): APPROVE — findings.md G3 (two P2s accepted: docs/shortcut
  hints describe the slice-1 end state, re-verified at the final gate;
  the pre-existing `sessions.spec.ts` stale-analysis test gap).

## 2. Slice 1 — desktop panels

- [x] 2.1 `shared/ui/SplitHandle.svelte` (overlaid, pointer + keyboard +
  reset + ARIA value/bounds) on both edges; the sizing policy from 1.1.
  Verify: drag/keyboard/reset/clamp specs; 320px, 200% zoom, reduced
  motion; axe on the separators.
- [x] 2.2 Left width states: expanded/rail/hidden with the transition table;
  header toggle expanded↔rail (from hidden → lastShown); rail tooltips
  (focus + hover); ward icon expands + opens (`selectWard`). Verify: rail
  specs (names, disclosure, Karta + `.wordmark .brand-text` in the rail).
- [x] 2.3 Right panel resizable; the effective tab from 1.4. Verify:
  "complementary absent when closed" (the real assertion) still holds.
- [x] 2.4 Shortcuts with the policy (exact chords, `preventDefault`,
  `defaultPrevented`/`isComposing`/`repeat`/open-dialog guards). Verify:
  shortcut specs incl. draft/caret/selection preserved and browser-default
  suppression.
- [x] 2.5 Phase gate (gpt-6.1-sol frontend; gpt-6.1-terra on the store/
  stream change); `pnpm check`, `pnpm build`, full Playwright; screenshots
  (rail, resized, drawer) in findings.md. Gate: sol APPROVE (round 2);
  terra ten rounds (findings.md G5) — every client-fixable finding fixed
  with a spec; the remaining P1s share one root cause (the state response
  does not name its terminal event; two failure modes around the 500 ms
  snapshot grace) whose fix is a contract addition this change excludes →
  accepted and recorded with the contract-first follow-up (findings.md
  G5 round 10 D + T25, signoff.md §6).

## 3. Closure

- [x] 3.1 Final zbot-reviewer pass (DoD: NOT-READY → fixed → READY-FOR-
  ARCHIVE; the fixes are listed in signoff.md §2); P0/P1 fixed or
  dispositioned with the contract-first follow-up (findings.md G5 round 10,
  signoff.md §6); P2s in findings.md; `task verify` with the dev stack
  stopped — every task green except the machine-qualified backend budget
  gate (load-flaky on this box; the Go suite is untouched — signoff.md §4);
  archived as `2026-11-28-workspace-panels`, scenario audit PASS
  (signoff.md §4).

## Follow-up proposals (NOT this change)

- `ui-preferences` — daemon-owned layout persistence (`~/.zbot/config/
  ui.yaml`, `GET/PUT /api/ui/preferences`, contract-first; the
  desktop-shell offline scenario re-worded to "the SHELL writes no browser
  storage").
- `rail-peek` — hover/focus flyout from the rail, with click and keyboard
  equivalents (after a soak on slice 1).
- The `desktop/` Wails shell change — window geometry, native menu commands
  for the toggles, drag regions behind `shared/platform`.
