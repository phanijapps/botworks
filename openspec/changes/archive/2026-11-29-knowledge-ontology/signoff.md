# Signoff — knowledge-ontology

## 1. What shipped
- **The memory's types are data, not code.** An `OntologyType` registry in
  the alaya LadybugDB (schema v5; identity `kind:key`) seeded with the
  seven entity roots and ten relation roots, each with a definition; every
  type name already stored is registered verbatim as a **retired, legacy**
  entry for review (frequency is not approval) — legacy entity labels
  under `other`, the relation labels the distiller had been using
  visible at last. `Entity.type` stays the coarse root (non-breaking);
  `Entity.ontology_type` carries the precise key, backfilled from the root,
  searched by a type or any accepted descendant.
- **The distiller grows the registry by evidence.** The prompt carries the
  registry snapshot and an authoritative output contract; the model reuses
  or proposes ≤ 3 entity types per session (snake_case name, one-sentence
  definition, accepted parent). A proposal is one vote per session and
  counts only when name + parent + definition match; the third matching
  session accepts it — and the crossing batch assigns the promoted type;
  the operator accepts earlier (and re-accepts a retired name after
  review). An undeclared type gets ONE correction completion naming the
  labels and the choices, then a named failure — never `other`. Caps are
  visible everywhere (128 accepted / 64 pending); at the accepted cap a
  candidate is **blocked** — persisted as an `accepted_limit` row that a
  later vote does not override; the operator decides.
- **One transaction per session, one event.** `ApplyDistillation` holds
  `s.mu` through preparation and the driver commit; votes → accepted
  types → entities → observations → relationships → the marker in ONE
  LadybugDB transaction (a dangling endpoint fails the batch; the real
  driver's rollback is tested). Marker rule: success and dead-letter are
  terminal, a failed-attempt marker is retryable and replaced by success.
  Every refused, capped, omitted or skipped item reaches the outcome's
  account and the worker's log; the success event carries the committed
  record and entity ids.
- **Explainability surfaces.** The eighth agent tool `knowledge_schema`
  (read-only); contract **0.4.0** — `GET /api/knowledge/types[?kind&status]`,
  `GET …/{id}` with its proposals, `PATCH …/{id}` (`expected_revision` +
  `accept|retire`, the `api_token` bearer when set, refused on an exposed
  bind without one, typed 409s) over a narrow `OntologyService` injected in
  `cmd/zbotd`; Settings → Advanced "Knowledge types" card (quota usage,
  each type's evidence, both decisions with confirmation, the daemon's
  reason verbatim) through the shared transport; conformance scenario
  `knowledge.types` on both clients.
- **Rollout proven on a clone of the operator's graph**: 1,172 records /
  83 entities / 69 relationships / 110 contributions / 23 markers, digest
  identical across the migration; 24 types = 17 roots + 7 legacy relation
  labels (`competes_with`, `operates_in`, `sensitive_to`, `ticker_of`,
  `intervenes_in`, `reports_on`, `pegged_against`), the same kind-qualified
  inventory on two opens; `ontology_type` = root everywhere (explicit
  `IS NULL` check). A newer schema is refused numerically before any
  write; the intermediate v5 shape is detected and recreated.

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan, gpt-6.2-sol): 8 P1 / 1 P2 → folded; the plan got simpler
  (legacy retired not accepted; `(kind,key)` identity; `type` non-breaking;
  one transaction through a transaction-scoped path; quotas durable).
- G2 (implementation, gpt-6.2-sol): 7 P1 / 2 P2 → **all folded** with
  tests. The P1s: the failed-attempt marker made later commits impossible;
  the crossing vote could not assign; safeguards (refused-without-ancestor,
  retired precise type, relation proposals) unenforced; quota/refusal
  evidence did not reach the operator; "atomic" unproven by the fake;
  the migration guard lexically compared versions after writes and the copy
  proof migrated in place; the frontend transport bypassed the shared
  client and the server lacked the exposed-bind protection. The P2s:
  precise types/affected ids on secondary reads; clean code + honest
  docs/checkboxes (the legacy definition now promises only what the
  service does — and the service accepts a retired name).
- G2f (final, on the G2e fold-in, gpt-6.2-sol): **ready for sign-off**
  — no P0/P1; 3 non-blocking P2s folded (the resolver test's two missed
  regressions, the comparator's timestamp precedence, stale helper names).
- G2e (confirmation on the G2d fold-in, gpt-6.2-sol): **ready for
  sign-off** — no P0/P1; 4 P2s folded (the resolver's rule shared from
  `internal/typeref`; the collision scan over the whole accepted set; the
  comparator pinned; the list probe that catches the old encoding).
- G2d (confirmation on the G2c fold-in, gpt-6.2-sol): 1 P1 / 3 P2 →
  folded: the highest marker refuses, the SURVIVING marker selects the
  migration (a stale legacy marker could have skipped the v5 step on a v4
  shape); collision parity with the resolver; a structured cap verdict;
  the remaining proof gaps.
- G2c (confirmation on the G2b fold-in, gpt-6.2-sol): 5 P1 / 3 P2 → all
  folded in with tests: the refusal before the legacy rename (read from
  every meta table); the v4 fixture as the v4 SHAPE; the omitted entity
  gated by resolved id; typed 409s for the acceptance blockers
  (contract-first); the id-first typed upsert (no duplicate by id or
  alias). One P2 recorded as not done (a lock-entry regression test).
- G2b (confirmation on the G2 fold-in, gpt-6.2-sol): 8 P1 / 3 P2 → all
  folded in with tests. The P1s: the version guard after writes; a copy
  proof that could not prove a v4→v5 migration (and a vacuous node
  digest); a lock-bypassing marker read and unvalidated CREATE rows; 
  re-acceptance without hierarchy/alias checks; links to an omitted
  entity; the silent fourth proposal; a promotion leaked by the fake's
  rollback; the 403 and retired-name acceptance missing from the
  contract.

## 3. Verification
- `CONTRACT_CHANGE=1 task verify` **exit 0** after the final edit (stack
  stopped): gates OK (1.1, 5.3, 5.5, 5.7), codegen zero drift (the 403 and
  the two acceptance codes in both clients), lint 0, `go test -race
  ./...` green, budget **28.7 s of 32** (the final edit), conformance green (incl.
  `knowledge.types` on both clients), svelte-check 0 errors, Playwright
  **187**, the frontend build.
- `task test:alaya:ladybug`: green (alaya 125 s, ladybug 13 s under
  `-race`, the new tests on the real driver too); the copy proof on a
  fresh clone with the final binary: PASS (24 types; every field of
  1,172 records, 83 entities, 69 edges, 110 contributions and the markers
  hashed — JSON-encoded, asserted mutation-sensitive — and identical; the
  operator's copy is at v5 — the dev stack's intermediate shape —
  recreated: that is the REPAIR proof; the v4 → v5 MIGRATION is proven
  separately by the synthetic fixture in the v4 shape: registry tables
  and the column dropped, the starting shape asserted raw, the same
  digest across).
- Frontend: `pnpm check` 0 errors; `tests/knowledge-types.spec.ts` 5/5.
- Contract-first: the contract, both generated clients and the handler
  landed together (`e9b17ae`); `task codegen` in verify proves zero drift.

## 4. Open (follow-ups)
- **Slice 3 `distill-relations`** (on the operator's word): relation-type
  proposals (refused at the boundary today), the relation write gate
  (`knowledge_connect` unchanged), rename, a `Mentions` edge, graph
  traversal, and a "refused proposals" listing on the card (evidence
  without a type row is stored and reported in the log, not listed).
- The worker embeds resource-index records too (no kind predicate);
  kind-scoped recall's vector candidates come from a kind-agnostic top-100
  (memory-recall follow-up).
- The macOS ONNX runtime entry path is unverified; linux-arm64 is not
  provisioned by the setup.
- `chat.default-model` remains the one open contract gap;
  `analysis.precedence` deferred; `tokenizer.cache-location` partial.
- **Rollout is the operator's**: stop every daemon → copy
  `~/.zbot/data/alaya` aside → start the new daemon once (the registry
  tables are created and seeded on that first open; the operator's live
  database was opened by an intermediate shape during development and is
  repaired by the same step — proven on a clone of it).
- Still the operator's: the tracked `backend/zbotd` (three wire kinds old
  now) — rebuild and commit once, or drop the artifact; the write-once
  seed `~/.zbot/config/prompts/tools.md` still heads its memory section
  with the first retired capability name (user content, by hand).
