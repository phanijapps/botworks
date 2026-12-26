# Tasks: memory-browse

## 0. Contract first

- [x] 0.1 `contracts/openapi.yaml` 0.4.0 → 0.5.0: `400` declared on every operation that binds a parameter (marketplace search found missing); the wire schemas DEFINED from the domain types (`MemoryRecord`, `MemoryProvenance`, `RecallHit`, `RecallLane`, `Entity`, `Relationship`, `Subgraph`, `Dossier`, the page shapes; `additionalProperties: false`); `GET /api/memory/records` (`q` trimmed non-blank ≤ 512, `kinds`, `tags`, `subject`, `entity_id`, `since`, `until`, `limit` 1–100; no cursor), `GET /api/memory/records/{id}/history` (`HistoryPage` with `truncated`), `GET /api/knowledge/entities` (`q` prefix ≤ 512, `type` root, `ontology_type` precise, `limit`), `GET /api/knowledge/entities/{id}` (`depth` 1–3, `limit`); 400 `invalid_input`, 403 `loopback_only`, 404, 503 `unavailable` documented; `Cache-Control: no-store`. `CONTRACT_CHANGE=1 task codegen` — zero drift; the diff recorded in findings.md.
- [x] 0.2 `contracts/conformance-scenarios.json`: `memory.search` (recall with filters, the resource drop, a 400 on a bad kind, history from either revision, a 404) and `knowledge.entities` (prefix, the root `other`, the precise type with expansion, the dossier + 404, the loopback-only 403 where the fixture can show it).

## 1. Backend

- [x] 1.1 `backend/alaya`: `BrowseRecall(ctx, req)` (the tool path's recall minus the resource kinds, placed below `Dispatch` — the agent path unchanged), `BrowseHistory(ctx, id)` (the chain walked both ways via `supersedes`/`superseded_by`, bound 20, `truncated` judged at the actual ends, a reserved anchor = unknown), the dossier's records filtered; `BrowseAbout`; tests on both drivers: parity with the tool for the same args/limit on the keyword and graph lanes (no embedder is attached in the system tests — the vector lane is the recall pipeline's own suite; the resource-kind drop and the reserved anchor are planted in the fake's store and skip on Ladybug, where the daemon's index writes them through its own path); the chain from the oldest, middle and newest anchors at exactly 20 and at 21; the dossier filter; `AGENTS.md`.
- [x] 1.2 `backend/internal/server`: `guardBrowse` — an outer middleware for the four route prefixes that answers 403 `loopback_only` on an exposed bind and sets `Cache-Control: no-store` BEFORE the generated wrapper (a malformed request on an exposed bind gets the 403, never a 400); `Routes()` builds the generated glue with `HandlerWithOptions` + an `ErrorHandlerFunc` writing the `Error` envelope (typed 400 `invalid_input` naming the parameter) for every route, with the `400` declared on every operation that binds a parameter (0.1); `memory_handlers.go` over the narrow `AlayaReader` (Recall, History, FindEntities, About) injected from `cmd/zbotd` (the adapter in the composition root; the package never imports alaya); strict parsing; the 404 rule for a nil/non-matching anchor; the shared dossier cap; status+count logging only; `memory_test.go` through `Routes` with a fake reader (every scenario of the api-contract delta; generated binding failures → typed 400 on both binds; a legacy route's binding failure → the JSON body).
- [x] 1.3 `backend/cmd/zbotd`: the exposed-bind detector treats an empty host (`:port`) as exposed (test); wire the reader adapter; `--seed-memory <file>` (a composition-side helper: records and entities written through `alaya` at start, for fixtures; refuses a home that already has an alaya database); `internal/apiconformance/daemon.go` passes the flag when launching the fixture, pointing at a deterministic seed under `testdata/`.
- [x] 1.4 Both conformance scenarios green on the Go driver (`task test:conformance`), asserted through the generated client only: the seed holds a corrected record (a two-link revision chain), the scenarios send the precise type filter and assert the shared dossier cap with `limit=1`; a resource-index record cannot be seeded through the real path — that exclusion is proven at the alaya layer (1.1).

## 2. Frontend — the Memory view

- [x] 2.1 `features/memory/memory-rules.ts`: pure derivations — filters → params, hit → card model (kind label, confidence band, provenance label, resolvable-session check), the radial layout (stable positions from ids), the keyboard model (next/previous/open/back) — unit-tested (`pnpm test:unit`); the debounce + abort + latest-request guard as a tiny tested helper. (`parseRecallOutcome` lives in `chat-stream` only — 2.5.)
- [x] 2.2 `shared/api/client.ts`: the four calls through `callOperation` (abort → silent, not "daemon unreachable"); `AbortSignal` honoured; `Cache-Control` left to the daemon.
- [x] 2.3 `features/memory/{Memory,SearchPane,RecordCard,GraphPane,Neighbourhood}.svelte`: the two panes (APG tabs), cards with provenance + "Open session" (app-owned callback, only when resolvable) + the history expander + entity chips → Graph; the Graph pane's browse mode (root filter incl. `other`, precise type filter), the depth-1 SVG neighbourhood (tokenized fill/stroke, `aria-hidden`) with its list alternative, breadcrumb + back, the persistent status line; the states table from design.md (one honest no-match state; unreachable vs HTTP error; health off/unknown); "as of" + refresh; the refine prompt on a full page; semantic tokens only.
- [x] 2.4 `app/App.svelte` view `'memory'` + `app/Sidebar.svelte` `Memory` row (expanded, rail and drawer; `aria-current`; tooltip); back to the conversation on a session pick.
- [x] 2.5 `features/chat-stream`: `parseRecallOutcome` in `steps.ts` + `RecallOutcome.svelte` in `WorkSteps.svelte` — per call (matched by call id), "Memories returned by recall" chips (content, score, lanes), empty/malformed/error fallbacks.
- [x] 2.6 `frontend/AGENTS.md`: the `memory` feature folder; "the view is read-only"; the abort/latest-guard rule.
- [x] 2.7 Playwright: `tests/memory-browse.spec.ts` (both scenarios with the API stubbed: search → cards with provenance, the history expander, an entity chip → Graph centred, a neighbour re-centre, browse + `other`, keyboard-only traversal, rail `aria-current`, drawer navigation, the tabs' `aria-controls`, every state incl. stale-answer loss with `page.clock`, abort-as-silent) and axe in separate real-timer tests; `tests/work-recall.spec.ts` (mixed, empty, malformed outcomes).

## 3. Docs

- [x] 3.1 `docs/product/product-context.md` (the Memory view); `docs/development/cli.md` (the browse endpoints, loopback-only, top-N); `docs/architecture/memory-graph-ladybugdb.md` (the read surface; the `:port` detector fix).

## 4. Verification

- [x] 4.1 `task lint:backend`, `CONTRACT_CHANGE=1 task gates:backend`, `go test -race ./...`, `pnpm check`, `pnpm test:unit`, `task test:conformance`, `task budget:backend` under 32 s warm.
- [x] 4.2 `CONTRACT_CHANGE=1 task verify` green (stack stopped, restarted after).

## 5. Review and hardening

- [x] 5.1 G1 (plan): the zbot-reviewer subagent (read-only; gpt-6.2-sol as the second mind) over proposal/design/specs/tasks — every P0/P1 folded into the plan before 0.1 (done once; re-confirmed after the fold).
- [x] 5.2 G2 (DoD): the zbot-reviewer subagent over the change scope (code, tests, docs, the five constitution boundaries) — every P0/P1 fixed; P2s fixed or recorded in findings.md; confirmation rounds until "ready for sign-off".
- [x] 5.3 Re-run `CONTRACT_CHANGE=1 task verify` green after the fixes; `signoff.md` written; archive.
