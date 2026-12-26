# Signoff — distill-relations

## 1. What shipped
- **Edges the operator can trust.** Contract **0.6.0**:
  `GET /api/knowledge/relationships/{id}` — one edge with its derived
  summary (`support` = distinct sessions, the `basis` mix with `unrecorded`
  for a legacy edge, first/last support, `type_status` ∈ accepted |
  proposed | retired | unregistered), its type's definition, and its
  contributions — bounded, newest first, `truncated` — each with its
  provenance, basis, the requested type, the asserted endpoints, the record
  ids and the records themselves (superseded = historical). The dossier's
  edges carry the summary through one batched query.
- **Typed by the registry**: relation types go through the proposal loop
  like entity types (the third DISTINCT session promotes; caps shared);
  a pending type is usable only with its matching proposal in the current
  extraction, written under its accepted parent with the requested type on
  the contribution — never relabelled; the crossing batch writes under the
  promoted key; a retired verb is refused by name and never falls back
  (the operator's seven retired labels stay in use visibly, with the
  re-accept path). The snapshot lists relation definitions.
- **Declared-only endpoints, for real**: the two-pass declaration resolver
  — every declared entity's id feeds a batch-local index; a declared name
  that is only another row's alias refuses the batch before any upsert; two
  claimants refuse; the store-wide `endpointID` bypass is gone.
- **Evidence** (schema **v6**: the `RelationshipContribution` ledger — DDL
  proven on the pinned driver; no backfill): relationships cite ORIGINAL
  observation slots (the parser's `slotMap` survives the cap and the
  compaction) and a basis; a `stated`/`implied` edge needs at least one
  observation this batch created, merged or matched as an identical
  duplicate — co-mention is not evidence; `inferred` edges are candidates,
  never written. One unit per edge per session (an agent's: per
  execution; a call without one records one non-deduplicated unit and never
  converges the edge), same-batch citations folded (the strongest
  basis, the union of records), the identity checked BEFORE convergence —
  a retry never inflates support. The confidence is a corroboration
  heuristic by basis, documented as never a probability.
- **The write gate**: `knowledge_connect` accepts only accepted verbs (a
  typed refusal lists them), an unresolved `ent_…` is a dangling reference
  (never a new entity named by an id), a name miss creates the endpoint
  (reported as `created_endpoints`), the `confidence` argument is ignored;
  endpoints, edge and unit commit in ONE driver transaction; the event
  reports the committed ids after commit or rollback.
- **The inspector** in the Memory view's Graph pane: relationship chips
  (`aria-pressed`; → on a row reaches them, Enter opens, ← / Escape
  returns; rapid re-selection cancels the stale answer) open the evidence —
  the verb's definition and status badge (retired in use: "cannot assign"
  with the registry link through an app callback; proposed: requested and
  recorded type; unregistered), the basis mix, support, first/last, the
  contributions with their records (superseded marked historical) and
  "Open session" when resolvable; a legacy edge reads "evidence not
  recorded"; the drawing highlights the selected edge. The Work tab shows
  a connect step's verb, its created endpoints and a refusal's accepted
  list.
- **The harness, frozen first**: `relation-governance.json` (9 cases with
  hand-adjudicated edges, units, support, basis, status and reported lines
  — a positive control, co-mention, inferred, a hole before a valid
  observation, pending-under-parent, promotion with the crossing batch, an
  existing-but-undeclared endpoint, negation, hypothetical) replayed
  through the real parse and commit; the driver rules on both engines
  (replay never inflates, citations fold, the gate, one transaction, the
  declaration resolver, the retired verb, the crossing promotion); the
  migration proven on a clone of the operator's graph.

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan, gpt-6.2-sol): 10 P1 / 2 P2 → folded (slots not positions; the
  ledger key; the kinded gate; the ambiguity-safe resolver; Connect's one
  transaction; symmetry deferred; bounded detail; contradictory specs;
  the frozen harness; DDL proven first; the budget plan). G1b: 6 P1 / 4 P2
  → folded (the preflight sequence; `ConnectObserved`'s own `withTx`;
  existing-store ambiguity; the node-pattern mistake — caught by the
  engine probe; the retired-verb semantics; a deterministic detail).
- G2 (implementation, gpt-6.2-sol): 7 P1 / 5 P2 → folded (a sessionless
  connect deduplicated and converged; a refused proposal authorized a
  verb; the declaration index dropped spellings and ids; malformed
  evidence; the event's ids; the migration proof; the harness compared no
  evidence; Work labels; the inspector; the summary's aggregation; test
  helpers on the production surface). G2b: 5 P1 / 3 P2 → folded (null →
  slot 0; the clone proof on genuine v4; the ledger rollback read; empty
  sessions counted; one spelling probed; the fake's parallel edges; the
  per-edge lookup; unpinned tests). G2c: 2 P1 / 3 P2 → folded (the
  rollback had no ledger row to undo; the v4 fixture kept the v6 ledger;
  the neighborhood dedup unpinned; the click-only focus and axe while
  open; the attribution pinned to its unit). G2d: **ready for sign-off**
  (3 P2 test gaps folded: raw + distinct edge counts, the click-only leg
  before any keyboard use, the exact per-unit attribution).

## 3. Verification
- `CONTRACT_CHANGE=1 task verify` **exit 0** after the final edit (stack
  stopped; the last run after the G2d fold): gates OK, codegen zero
  drift (0.6.0 in both clients), lint 0, `go test -race ./...` green,
  budget **29.6 s of 32** (baseline 29.6 — no shave needed), conformance
  green (incl. `knowledge.relationship` — 21 scenarios / 3 gaps),
  svelte-check 0 errors, Playwright **203**, the frontend build.
- The real-driver suite (`ALAYA_DRIVER=ladybug`): the transactional and
  replay cases (the ledger's rollback unfiltered — a valid edge's unit
  written, then the dangling edge; nothing survives), sessionless units
  (corroboration, not sessions), every raw spelling probed, and the
  migration proofs — the operator's copy (a v6 copy with an empty ledger
  downgraded on the clone to the v5 shape; relationships, precise types
  and the ledger hashed; no contribution fabricated; reopen twice) AND a
  synthetic genuine-v4 fixture on every run (no registry, no column, no
  ledger; the backfill; the ledger recreated empty).
- The engine probe (2026-11-30): a node table with a derived string PK;
  no secondary index; a duplicate PK is a runtime error; a relationship
  table cannot be matched as a node pattern; an empty list cannot be bound.

## 4. Open (follow-ups)
- Symmetric verbs (a legacy reverse edge beside a new symmetric one is a
  migration question of its own); inverse mappings; temporal validity;
  arbitrary edge properties; a path tool; multi-hop recall expansion
  (benchmarked first); agent strict endpoint creation; a `Mentions` write.
- The operator's retired relation labels in use: visible on the Knowledge
  types card with the re-accept path (no manufactured proposals).
- Deleting or editing edges from the UI (read-only stays).
- `chat.default-model` remains the one open contract gap; the macOS
  runtime entry path is unverified; linux-arm64 is not provisioned.
