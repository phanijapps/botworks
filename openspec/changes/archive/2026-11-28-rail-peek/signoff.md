# Signoff — rail-peek

## 1. What shipped
`app/WardPeek.svelte` (the flyout), `app/rail-peek-rules.ts` (the
interaction table as a pure reducer + `peekPlace`), `Sidebar.svelte`
wiring (441 lines), the shared `wardRow` snippet, `tests/rail-peek.spec.ts`
(13), `tests/unit/rail-peek-rules.test.ts` (9), the tooltip spec under a
stepped clock with every assertion unchanged; docs
(`frontend-shell.md`, `frontend/AGENTS.md`, `product-context.md`).

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 3 P1 / 18 P2 → plan fixed before apply.
- Implementation: five defects the tests found (the per-ward `{#if}`, the
  rail CSS reaching through the `<li>` — rows 0×0 and nameless in
  Chromium's tree —, the scroll-close, → on the flyout, the harness).
- G2 (DoD): 1 P1 (another ward's icon left the first peek open) / 11 P2
  → all fixed; `minUsableHeight` measured to 200 (the plan's 160 could
  never flip — the footer leaves ≈181 px).

## 3. Test evidence
Unit 9/9 (suite 59/59); Playwright 13/13 — hover intent, sweep + touch +
tap, hoverable/dislodgeable (1.4.13), keyboard (focus alone = tooltip; →,
Tab-out, ←, Escape, idempotent →), act without expanding, the empty ward,
transience (PUT counters around a post-toggle baseline; ⌘B / ⇧⌘B /
breakpoint close it and it stays closed), focus-on-icon-alone, the roster
reload, axe in both themes (with and without sessions, a row focused),
768 px fits, the low-icon flip at the measured geometry.

## 4. Verification
`task verify` with the dev stack stopped, 2026-11-28 19:19 — every stage
green (see client-conformance's signoff for the numbers); Playwright 178;
exit 0. Stack restarted after.

## 5. Archive + audit
`openspec archive rail-peek -y`; `desktop-shell` +3 requirements (ADDED
only: nothing lost); `openspec validate --specs` passes.

## 6. Accepted limitations
- A null `relatedTarget` on focusout is never a close (WKWebView buttons
  take no focus on click): enforced by a reducer unit case, not by
  Playwright — Chromium always focuses buttons.
- Hover-intent is 400 ms and the leave grace 120 ms (constants); a
  pointer that leaves the icon for the flyout crosses both timers through
  one shared cancel.
