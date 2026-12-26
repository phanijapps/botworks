# Signoff — workspace-panels

**Change:** `workspace-panels` — desktop-grade workspace panels: one app-owned
layout model (preferred vs effective modes/widths, the sizing policy), the
left sidebar's width states (expanded / rail / hidden) with accessible
separators and shortcuts, focus recovery, the a11y debt (static live
indicators, APG tabs, truthful rail), and ONE shared session stream owned by
the session entity (Chat and the Context panel are views). Frontend only; no
contract change.
**Branch:** `feature/provider-plane-and-model-catalog`. **Date:** 2026-11-28.
**Status:** complete — gated (G3 slice 0; G5 slice 1, ten rounds),
DoD-passed (READY-FOR-ARCHIVE), verified (§4: every `task verify` task green
except the load-flaky machine-qualified backend budget, recorded for the
operator), archived as `2026-11-28-workspace-panels` with the scenario audit
below.

## 1. What shipped

- **The layout model** — `app/layout-rules.ts` (pure arithmetic; 11 of the
  15 unit tests under `node --test`: the worked numbers 768/480 → 408 and
  1280/480/560 → 360/560, the rail never grows the right past its
  preference, a capped panel returns to its preference, totality for
  non-finite inputs) + `app/layout.svelte.ts` (the runes store: preferred
  left mode/width/last-shown, right mode/width/tab preference/expanded and
  auto-opened step keys; the transient drawer; the measured viewport; the
  transition table). `App.svelte` composes it; the grid tracks come from
  the derived widths.
- **Panels** — left: expanded 200–480 (260) · rail 48 (wards only, 24px
  icon box with the overlaid running badge, explicit names, truthful
  disclosure, hoverable/focus tooltips with per-control Escape dismissal)
  · hidden; right: docked 280–560 (320) · closed; drawers below 768 / 1280
  as before. `shared/ui/SplitHandle.svelte` (APG window splitter: pointer
  drag with capture, ←/→ ±16 / ⇧ ±4, Home/End, Enter/double-click reset,
  value and effective bounds, idempotent drag teardown) and
  `shared/ui/ResizeMenu.svelte` (the clicks-only path — WCAG 2.5.7) on both
  docked panels.
- **Shortcuts** — ⌘/Ctrl+B, ⇧⌘/Ctrl+Shift+B, ⌘/Ctrl+J: exact chords (one
  modifier), `preventDefault` when handled, skipped for handled/composing/
  repeated/Alt events, open dialogs and the clear confirmation, and
  `contenteditable`; focus recovery to the header toggles when a docked
  panel collapses or closes under focus.
- **A11y debt** — static running indicators everywhere (Sidebar,
  ContextPanel, WorkSteps, the thread's working dots — WCAG 2.2.2), APG
  tabs (roving tabindex, arrows wrap, Home/End, activation follows focus),
  scroll containment, hover guards (incl. `base.css`), a pre-existing
  invisible "Collapse left sidebar" button fixed (its `collapse` class was a
  Tailwind utility).
- **One shared session stream** — `entities/session` owns the timeline
  (one EventSource per active research session) and consumes its terminal
  analysis decisions, ordered by event time against the newest known stamp;
  the state snapshot yields to a decision stamped within 500 ms before its
  request or after it and otherwise watermarks at `request − 500 ms`; a
  failed state request is not a snapshot; this-run awareness
  (`beginRun`/`analysisEpoch`) is scoped to the run's session. `shared/sse`
  bounds its dedupe (`RecentIds`, 1000), rebuilds the display view from a
  buffered replay published at a quiet boundary (≤ 2 s), and offers a
  lossless per-frame feed (`onFrame`) for consumers whose correctness must
  not depend on the 200-frame display window.
- **Docs** — `docs/architecture/frontend-shell.md` (current boundary,
  layout model, shortcuts, the stream ownership, the SSE truth, the
  recorded ordering limitation), `docs/product/product-context.md` (the
  live shell, SSE wording), `frontend/AGENTS.md` (the layout store, unit
  tests, the shots script).

## 2. Gate history (zbot-reviewer; findings.md G3, G5 rounds 1–10)

| Gate | Verdict → outcome |
|---|---|
| G3 slice 0 (sol) | APPROVE with 1 P1 fixed during the gate (Node-incompatible parameter property; wrong eviction assertion) + 2 P2 fixed (WorkSteps pulse; closed-panel stream test strength) + 2 P2 accepted (docs ahead → re-verified at closure; pre-existing stale-analysis test gap → fixed in slice 1) |
| G5 slice 1, round 1 (sol + terra) | NEEDS-FIXES: terra 1 P1 (replay could apply an old analysis to a new run) + 3 P2; sol 8 P2 (drag state surviving handle removal, tooltip survival/hoverability, no non-drag resize path, modifier exactness, shortcuts under the clear overlay, masked guard tests, a mislabelled screenshot) → all fixed |
| G5 round 2 | terra: 2 P1 (unbounded replay buffering; terminal frames truncated before Chat) + 1 P2 → fixed (2 s bound; `onFrame` feed; observable-frame test). sol: 2 edge cases (Escape outside the nav; tooltip position on hover→focus fallback) → fixed, plus a per-control dismissal found while testing |
| G5 round 3 | terra: 2 P2 (decision landing while Chat is unmounted + growing dedupe set; no replay regression tests) → fixed (entity-owned consumption; three specs). sol: 2 P2 (double-Escape cycling; ward key collisions) → fixed. sol: APPROVE |
| G5 round 4 | terra: 1 P1 (an old replayed decision could replace the current one on a partial replay) → fixed (monotonic decisions; partial-replay batch in the spec) |
| G5 rounds 5–9 | terra, one finding chain about decision ordering against the state snapshot: the unscoped run exception; receipt time suppressing a newer decision; an old frame invalidating the initial fetch; the quiet-period heuristic used as provenance; a failed state request as an empty snapshot; the request time as a lower bound; same-millisecond equality; the unbounded stamp→persist gap; the bounded execution list. Each was fixed with a spec at the time (provenance tags → event-time ordering → execution identity); rounds 5–9 are now SUPERSEDED history — see round 10 |
| G5 round 10 | DECISION (findings.md D, T23–T25): terra's T23 (the bypass terminal attributed to the root execution defeats the execution-identity derivation) and T24 (the bounded list vs persistence delay) showed that every remaining P1 shares one root cause — the client derives the snapshot's decision identity because `SessionState` does not name its terminal event — whose complete fix is a contract addition this change excludes ("No contract change", D-U1). Reverted to the simplest policy (event-time ordering; snapshot watermarked by its request less a 500 ms grace; failed request ≠ snapshot; session-scoped run) and ACCEPTED the one residual with its two failure modes (§6), recorded with the contract-first follow-up |
| DoD pass (sol, task 3.1) | NOT-READY → fixed: closure status ahead of evidence; the residual described inconsistently (2 s vs 500 ms, one mode vs two); stale counts; two spec scenarios without named acceptance assertions (placeholder destination; completion announcement); maintained docs still calling the shell a mock / no requests; dead code and comments from the superseded rounds; a test proving consumption by elapsed time. Re-verified below. |

## 3. Test evidence

- `pnpm test:unit` — 15 passed (`tests/unit/layout-rules.test.ts` 11,
  `tests/unit/recent-ids.test.ts` 4); `pnpm test` runs them before
  Playwright.
- `pnpm exec playwright test` — 138 passed: the 109 existing (every lane-A
  DOM/ARIA contract kept) + 29 in `tests/workspace-panels.spec.ts` (the
  grid at every breakpoint, the rail, focus recovery, APG tabs, one
  EventSource, collapse-during-stream with a reconnect-delivered frame, the
  tab preference and remount survival, static indicators + the completion
  announcement, axe on the rail / drawers / separators in both themes,
  separators (keyboard, pointer, reset, bounds), the sizing policy through
  real input (768 → 408 and a 360 centre; 1280 → 360/560; the rail never
  grows the right), width states by shortcut, the shortcut policy,
  tooltips (hoverable, Escape, per-control dismissal, key namespacing),
  320 px / 200 % / reduced motion, the drag teardown, the resize menus,
  research A → B re-docking, the collapsed live step, the 2 s replay bound,
  the long/partial replay, the decision landing while away, decision
  ordering by event time with a held state snapshot, the bounded execution
  list, the time fallback, a failed state request, the placeholder
  destination). `sessions.spec.ts` "a second run…" now awaits the replay it
  guards.

## 4. Verification

**`task verify` with the dev stack stopped** (`~/go/bin/task` on PATH), on
the final tree, 2026-11-28:

- `gates:backend`, `codegen` (zero contract drift), `lint`, `lint:backend`,
  `test` (30 packages under `-race`), `test:chitta:ladybug`, `build`,
  `check:frontend` (svelte-check 0 errors, 1 pre-existing CapabilityCard
  warning; `vite build` OK) and `test:frontend` (`pnpm test`: 15 unit +
  138 Playwright) — **all green**, run both inside `task verify` and
  individually (`/tmp/task-verify-rest.log`).
- `budget:backend` (rule 4.3, machine-qualified 30 s warm suite) —
  **load-flaky on this box today**: measured 31.3 / 30.2 / 30.4 / 30.3 /
  30.3 s under an ambient load average of 3.1–5.6 (the operator's desktop:
  Chromium, a `herdr` process at ~30 % CPU, zed, kwin), and `budget gates:
  OK` once standalone between those runs. The Go suite is byte-identical to
  the tip (`git diff --stat -- backend/ contracts/` is empty; this change
  touches no Go or contract file), so the overrun is environmental
  variance, not a regression — the 11-28 handoff recorded `task verify`
  green on this tip. **Operator action**: re-run `task verify` on a quiet
  box for the single green run on record, or revisit the machine-qualified
  constant in `scripts/backend-gates.sh` (go-rules 4.3) — not changed
  here (frontend-only change). Full logs: `/tmp/task-verify.log`,
  `/tmp/task-verify-final.log`, `/tmp/task-verify-final2.log`.

**Archive + scenario audit (3.1):** `openspec archive workspace-panels -y`
→ "Change 'workspace-panels' archived as '2026-11-28-workspace-panels'";
`openspec/specs/desktop-shell/spec.md` synced (+3 requirements, ~1 modified,
0 removed). Audit of the synced headers: the MODIFIED requirement
"Independently collapsible workspace sidebars" keeps BOTH original scenarios
(Toggle desktop sidebars; Open placeholder destination) and gains the four
delta scenarios (Open the live context panel; Width states with rules; The
centre keeps its floor at every width; Preferred width survives a small
window); the three ADDED requirements (Panels are resizable with keyboard
parity — 2 scenarios; Panels toggle by shortcut and recover focus — 2; Live
indicators do not blink indefinitely — 1) are present; every other
requirement and scenario of the spec is unchanged (the 11 pre-existing
headers all still present). `openspec validate --specs`: 37 passed, 0 failed
(two pre-existing requirement-length warnings on other specs).

## 5. Evidence

`evidence/rail-1440-dark.png`, `evidence/resized-1280-left360-right560-dark.png`,
`evidence/drawer-left-375-dark.png`, `evidence/drawer-right-375-dark.png`
(`node tests/_live/workspace-shots.mjs` from `frontend/`: the dev server with
route mocks; no run started).

## 6. Accepted limitation (recorded, with its contract-first follow-up)

**Decision ordering against the state snapshot.** `SessionState` returns
the latest analysis decision without naming the terminal event it came
from, so the client orders decisions by event time and watermarks the
snapshot by its request time less a 500 ms grace (the daemon stamps and
persists in-process — `finishAnalysis` → `emit` → insert — so the window
is milliseconds). One accepted root cause, two failure modes, neither of
which loses data (the state surface is the truth at every reconcile):

- **A (beyond the grace):** a decision stamped more than 500 ms before the
  state request yet persisted after the state query stays hidden until the
  next state refresh.
- **B (inside the grace):** two decisions within the 500 ms before a
  request plus a partial replay of the older one show the older decision
  until the next refresh — one analysis per run, so this does not occur in
  practice.

**Follow-up proposal (contract-first, `CONTRACT_CHANGE=1`):**
`SessionState.intent_analysis_event = { id, execution_id, timestamp }` —
after which the client compares identities directly and the grace
disappears. The nine reviewer rounds of client-side derivation (quiet-period
provenance, execution identity, the bounded list, the bypass attribution)
are recorded in findings.md G5 rounds 5–10 as the evidence that the contract
is the right place.

Other accepted limitations:

- The display window keeps the last 200 stream frames: the Work tab's
  analysis trail ends before a decision that landed > 200 frames back (the
  chip, session state, still lands it).
- Chat's volatile send state (`sending`, the pending bubble) does not survive
  a Chat remount — as before this change.
- WCAG 2.5.8 target size for the 6px separator handle is not machine-checked
  (the axe tags exclude 2.2); keyboard parity and the clicks-only menu are.
- At the 360px centre floor the chat's analysis chip clips — a chat-surface
  follow-up.
- Persistence, hover-peek and the Wails chrome stay their own proposals
  (D-U1).
