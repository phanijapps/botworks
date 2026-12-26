# Signoff — ui-preferences

**Change:** `ui-preferences` — the daemon remembers the shell: the preferred
layout and appearance live in `~/.zbot/config/ui.yaml` behind a typed
`GET/PUT /api/ui/preferences` (contract-first, `CONTRACT_CHANGE=1`); the shell
loads them once at start and saves the preferred state on change, never a
measured width, never a browser write; offline it runs on defaults. The
decision-identity residual from workspace-panels is closed in the same
contract pass (`SessionState.intent_analysis_event`).
**Branch:** `feature/provider-plane-and-model-catalog`. **Date:** 2026-11-28.
**Status:** complete — gated (G1: nine rounds, sol + terra APPROVE);
DoD-passed (NOT-READY → fixed → READY-FOR-ARCHIVE, §2); verified (§4: every
`task verify` task green except the machine-qualified backend budget at its
edge — recorded for the operator); archived as `2026-11-28-ui-preferences`
with the scenario audit below.

## 1. What shipped

- **The contract** — `UiPreferences` (layout: `left_mode`/`left_width`/
  `left_last_shown`/`right_mode`/`right_width`/`right_tab`; appearance:
  `theme` slug/`scheme`; `epoch`, `seq`), `GET /api/ui/preferences`
  (the stored fields + the reserved `epoch`), `PUT` (strict body, `epoch`
  and `seq` required via `allOf`, 400 `invalid_body` naming the field, 409
  `stale_write`), and `SessionState.intent_analysis_event { id,
  execution_id, timestamp }`. Both clients regenerated; the TS PUT type is
  the generated operation body (`UiPreferencesPut`), with a compile-time
  check that the GET shape cannot be PUT.
- **The daemon** — `backend/internal/uiprefs` (the document: `Load` —
  missing/unparseable = no preferences; `Validate` by field; `Save`
  atomic; write order `(epoch, seq)` vs the document's last accepted pair;
  `NextEpoch` over the counter file `config/ui.epoch` — a missing counter
  falls back to the document's last accepted epoch, an unreadable or
  malformed counter fails the reservation and is left as found) and
  `server/ui_preferences_handlers.go` (GET locks → loads → reserves →
  responds, never writing the document; PUT locks → strict decode → null
  check → validate → compare → accept → save). D-P1 amended: "last write
  wins" is defined CLOCK-FREE — a GET reserves the page a monotonic epoch,
  the page numbers its writes, the daemon accepts only a greater pair — so
  a page's own writes keep their order (the pagehide flush beats an older
  PUT the daemon already received) and a page loaded later always outranks
  an older page, whatever the clock did. `GetSessionState` names the
  terminal event its analysis came from.
- **The shell** — `app/preferences.svelte.ts`: load once at start (a field
  the user already changed — explicitly tracked `touched` sets in both
  stores — is left as set, even if toggled back); save on change: trailing
  400 ms debounce, coalesced behind a PUT in flight, an undone change never
  sent, a reversal while a PUT is in flight still sent after it — also by
  the pagehide flush (keepalive, the in-flight PUT aborted); a failed PUT is
  silent; offline (`available=false`) nothing is attempted. `entities/
  session`: decisions ordered by identity then event time at nanosecond
  precision (`timeline-event/stamps.ts`) — no grace. `tests/helpers.ts`:
  every spec gets a hermetic preferences daemon (context-level stub of the
  keepalive PUT + fallback route), after the suite was caught writing test
  residue into the operator's real `~/.zbot/config/ui.yaml` through the dev
  proxy (Chromium's post-pagehide keepalive fetches bypass all network
  interception).
- **Docs** — `docs/development/ui-preferences.md` (the file, the counter,
  hand edits, why there is no timestamp), `docs/architecture/
  frontend-shell.md`, `docs/product/product-context.md`, `backend/AGENTS.md`,
  `uiprefs/AGENTS.md`, `server/AGENTS.md`.

## 2. Gate history (zbot-reviewer; findings.md G1 rounds 1–9)

| Gate | Verdict → outcome |
|---|---|
| G1 round 1 (terra + sol) | NEEDS-FIXES: 3 P1 shared by both (a pending save not cancelled by a reversal; the pagehide flush losing keepalive behind a PUT in flight; "at default" ≠ "untouched") + P2s (sub-millisecond stamps; lenient PUT decoding; auxiliary test pages; a test passing early; unused API) → fixed (F1–F8) |
| G1 round 2 | 2 P1 (a reversal while a PUT is in flight lost; aborting a PUT does not undo a write the daemon received) + 2 P2 (a throttle, not a debounce; trailing JSON) → fixed (F9–F12); D-P1 amended with a write-order stamp |
| G1 rounds 3–6 | The stamp's wall-clock corner cases, one per round (equal-ms sends; a stale check and save not atomic; a flush overtaking a later page; a clock rollback disabling saves; a future-stamp guard; a stored stamp ahead of the clock) → each fixed, then the CLASS removed: the clock-free (epoch, seq) protocol (F13–F24) |
| G1 round 7 | 1 P1 shared (GET loaded outside the lock and rewrote the document — duplicate epochs, a GET overwriting a PUT, a broken/hand-edited file destroyed on read) → fixed: the counter lives in `config/ui.epoch`, GET never writes the document, the whole GET runs under the lock (F25–F27) |
| G1 rounds 8–9 | 2 P2 (a malformed counter silently resetting; two `{}` wordings) → fixed (F28, F29); a test that could pass without exercising the read-error branch → deterministic directory-at-path case (F30). **sol: APPROVE; terra: APPROVE** |
| DoD pass (sol, task 3.2) | NOT-READY → fixed: the 500 `io_error` responses added to the contract (GET: an unreadable/malformed counter; PUT: a write failure) and regenerated, with a handler assertion; the signoff's test inventory and gate heading corrected; superseded wording (`{}` for a broken file, `layout.load()`, "stamp") and an unused parameter cleaned; the pagehide tests now assert the flushed document and its `(epoch, seq)` through captured stub bodies. |

## 3. Test evidence

- `go test -race ./internal/uiprefs/ ./internal/server/`: `uiprefs` —
  missing/unparseable (4 shapes, unknown keys kept), round trip + 0600 +
  header, `Validate` (12 rejections by field name), write order (7 cases +
  `NextEpoch` (progression over the counter and the last accepted epoch, deleted-counter
  recovery, malformed/negative/empty/unreadable counters fail and are left
  as found, the document never written), atomicity (previous file intact,
  no temp left); `server` — GET on missing (epoch 1, 2; no document; a
  malformed counter → 500 `io_error`, the counter left as found);
  counter file), GET preserves a hand-edited and a broken document
  byte-for-byte until the next PUT, PUT/GET round trip incl. the accepted
  pair on disk and no reservation, null tab/full replace, overlapping
  writes in `(epoch, seq)` order (seq 4 lands, seq 3 → 409, a retry → 409,
  an older page's seq 99 → 409, a newer page → 200), every 400 by name
  (vocab, range, unknown keys root/nested, null objects/scalars, trailing
  `}`/`]`/two objects, absent epoch/seq, 70 KiB), broken file → epoch only
  → replaced by the next PUT, 20 rounds × 12 concurrent PUTs keep the
  greatest pair, 50 concurrent GETs → 50 distinct epochs with 10 racing
  PUTs, the route mounted; `crud_test` asserts `intent_analysis_event`.
- `pnpm test:unit` — 50: `stamps.test.ts` 3 (nanosecond precision, RFC 3339
  shapes, cross-ms ordering) + the earlier 47.
- `pnpm exec playwright test` — 165 = the 153 before this change + 1 (the
  nanosecond ordering case in `tests/workspace-panels.spec.ts`) + 11 in
  `tests/ui-preferences.spec.ts` (reload restores mode/width/tab/theme/
  scheme and the preference — not the capped — width; hidden remembered;
  offline: defaults, zero PUTs, empty browser storage; the race incl.
  reversals kept and saved; an undone change never sent + the trailing
  debounce; a reversal while a PUT is in flight; a newer page outranks an
  older one; pagehide flush + flush behind a held PUT (keepalive) + a
  failed PUT silent; a drag saves the clamped preference, ≤ 2 PUTs, the
  contract's keys only; unknown theme → Graphite, null tab clears) + the
  workspace-panels ordering specs now identity-based (incl. the
  nanosecond case).
- The operator's real `~/.zbot/config/ui.yaml` and `ui.epoch` stayed absent
  across every full-suite run after the harness fix.

## 4. Verification

**`CONTRACT_CHANGE=1 task verify` with the dev stack stopped**
(`~/go/bin/task` on PATH), on the final tree, 2026-11-28:

- Run 1 stopped at `lint:backend` — one `errorlint` finding in the new
  handler (`%v` → `%w` on a wrapped decode error); fixed, `task
  lint:backend` → 0 issues.
- Run 2: `gates:backend` (contract change declared) OK, `codegen` (redocly
  + both clients, zero drift) OK, `lint`, `lint:backend`, `test` (the Go
  suite under `-race`), `test:chitta:ladybug` … up to `budget:backend`,
  which failed at 30.5 s against the machine-qualified 30 s. The remaining
  tasks ran individually and are green (`/tmp/task-verify-uiprefs-rest.log`):
  `test:chitta:ladybug`, `build`, `check:frontend` (svelte-check 0 errors, 1
  pre-existing CapabilityCard warning; `vite build` OK), `test:frontend`
  (`pnpm test`: 50 unit + 165 Playwright).
- `budget:backend`: **at the edge, and this change moved the edge** — four
  retries at 30.1–30.8 s under an ambient load of 1.3–2.1, then `budget
  gates: OK` at 29.4 s on a quiet box. The gate's own ledger explains it:
  the suite was at "28.2 s + variance headroom" before, and this change
  adds one package (`internal/uiprefs`, ~1.0 s of `-race` startup floor —
  its tests run in 10 ms without it) plus the handler tests (~0.2 s). The
  gate is doing its job: **operator action** — either raise the budget by
  1–2 s with a note in `scripts/backend-gates.sh` naming the new package
  (the ledger's established pattern), or fold `uiprefs` into an existing
  package to shed the floor. Not changed here (a backend-gates constant is
  the operator's; the previous two signoffs recommended a quiet-box rerun).

**Archive + scenario audit (3.2):** `openspec archive ui-preferences -y` →
"Change 'ui-preferences' archived as '2026-11-28-ui-preferences'";
`openspec/specs/desktop-shell/spec.md` synced (+1 requirement, ~3
modified, 0 removed). Audit of the synced headers: "Daemon-independent
local preview" keeps its "Offline preview" scenario (re-worded per D-P6);
"Accessible overlays and theme control" keeps "Keyboard settings flow" and
"Theme preview" (re-worded) and "System appearance"; "A theme applies
everywhere without persistence" keeps "Every surface follows the theme"
(its text no longer says "until a daemon-owned preference exists"); the
ADDED "The daemon remembers the workspace layout and appearance" carries
its four scenarios (Reload restores the workspace; Offline keeps the
defaults; A broken file never blocks startup; An action that races the
load is kept); every other requirement and scenario is unchanged.
`openspec validate --specs`: all pass.

## 5. Accepted limitations

- Two windows on one daemon: the older window has the lower epoch and its
  saves are silently stale (409) — a single-window product; the newer
  window's choices win.
- Deleting `ui.epoch` by hand is unsupported: a live page's reserved-but-
  unwritten epoch could be handed out again (never a stored write's); a
  malformed counter fails every reservation (500 → the shell runs on
  defaults and saves nothing) until restored or removed.
- The decision ordering still uses event time between DIFFERENT executions
  (identity resolves the snapshot's own decision); sub-millisecond ties
  between two decisions are resolved by the stamp's nanoseconds.
