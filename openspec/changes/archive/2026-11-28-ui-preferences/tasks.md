# Tasks

## 0. Decisions (operator) — D-P1…D-P6 in design.md

- [x] 0.1 Decided (operator, 2026-11-28: "all approved"): D-P1 one endpoint
  pair + one file, full-replace PUT, no revision; D-P2
  `~/.zbot/config/ui.yaml` atomic 0600 human-editable, missing/unparseable
  → defaults; D-P3 theme = validated slug, unknown → Graphite; D-P4 save
  on user action debounced 400 ms + coalesced, pagehide keepalive flush,
  failed PUTs silent, load never overwrites a user action, measured widths
  never sent; D-P5 fold in `SessionState.intent_analysis_event`; D-P6 the
  spec re-wording.

## 1. Slice 1 — contract + daemon

- [x] 1.1 `contracts/openapi.yaml`: `UiPreferences` schema, `GET/PUT
  /api/ui/preferences` (CONTRACT_CHANGE=1); if D-P5: `SessionState.
  intent_analysis_event`. `task codegen` (apigen + TS client), zero drift.
- [x] 1.2 `internal/uiprefs`: `Load` (missing → zero, parse error → err),
  `Save` (atomic, 0600), `Validate` (enums, widths, slug), the YAML shape
  with its header comment; `AGENTS.md`. Verify: unit tests over a temp
  home (round-trip, missing, garbage, range rejects, atomicity — no
  `.tmp` left, previous file intact after a failed write).
- [x] 1.3 `server/ui_preferences_handlers.go`: GET → the reserved epoch
  only on missing/parse failure (WARN logged; the document never written;
  a malformed counter → 500), PUT → 400 `invalid_body` naming the field,
  409 `stale_write` on an old pair, 200 with the stored document. Verify: handler tests (httptest, temp
  home) mirroring `distillation_handlers_test.go`; `routes` mounted via
  the generated glue; `server/AGENTS.md` updated.
- [x] 1.4 (D-P5) `GetSessionState` returns `intent_analysis_event` from
  the latest terminal row. Verify: a handler test asserting the three
  fields.

## 2. Slice 2 — the shell

- [x] 2.1 `shared/api/client.ts`: `getUiPreferences` / `putUiPreferences`
  over the generated types (`null` on failure). Verify: unit (node:test)
  of the body shaping? — the client is `fetch`-bound; covered by e2e.
- [x] 2.2 `app/preferences.svelte.ts` coordinator (owns the load; calls
  each store's `restore()`/`normalized()`, reads `snapshot()`) with
  explicit per-store `touched` tracking; `(epoch, seq)` per send; trailing
  debounce 400 ms + coalescing behind a PUT in flight; undone changes never
  sent; `pagehide` keepalive flush (also for a reversal behind a PUT);
  unknown theme → Graphite. Verify: e2e — reload restores (mode, width, tab, theme,
  scheme) when the daemon answers; defaults + zero PUTs offline; a toggle
  before the GET answers is not overwritten; a drag sends the clamped
  preference and ≤ 2 PUTs per gesture; the PUT body carries no viewport
  field; `shell.spec.ts` "no persistence" still asserts empty browser
  storage.
- [x] 2.3 (D-P5) `entities/session`: decisions ordered by
  `intent_analysis_event` identity (event id / execution id / timestamp),
  the grace removed; the fake-stream specs from workspace-themes'
  sibling (workspace-panels' ordering specs) adapted: a partial replay
  never replaces the snapshot's decision, a decision newer than the
  snapshot lands, a failed state request is still not a snapshot.

## 3. Docs, gate, closure

- [x] 3.1 Docs + phase gate (terra on the contract/daemon/ordering, sol on the shell): nine rounds, F1–F30 fixed (findings.md G1), both APPROVE; D-P1 amended (design.md "Amendment at implementation"). Docs: desktop-shell offline + theme-preview scenarios re-worded
  (D-P6); `docs/product/product-context.md`, `docs/architecture/
  frontend-shell.md` (persistence daemon-owned), `backend/AGENTS.md`
  (uiprefs), operator note on `ui.yaml`. Phase gate (terra on the
  contract/daemon, sol on the shell).
- [x] 3.2 Final zbot-reviewer pass (DoD: NOT-READY → fixed → READY-FOR-
  ARCHIVE; signoff.md §2); `CONTRACT_CHANGE=1 task verify` with the dev
  stack stopped — every task green except the machine-qualified backend
  budget at its edge (29.4 s OK on a quiet box; 30.1–30.8 s under ambient
  load — the new package's `-race` floor; signoff.md §4); archived as
  `2026-11-28-ui-preferences`, scenario audit PASS (signoff.md §4).

## Follow-ups (NOT this change)

- Per-ward layouts; import/export of `ui.yaml`; the Wails chrome reading
  the same file.
