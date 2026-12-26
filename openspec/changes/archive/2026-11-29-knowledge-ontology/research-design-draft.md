# `knowledge-ontology` — slice 2 design draft

## 1. Registry and v5 migration

Add `KnowledgeType` nodes with immutable `key` (`kind:original_name`), `kind` (`entity|relation`), canonical `name`, `definition`, `aliases`, `parent_key`, `status` (`proposed|accepted|retired`), and origin and last-decision provenance. Add `TypeProposal` nodes keyed by `(type_key, session_id)`, with the proposed definition, parent and host-stamped provenance. Return distinct-session support and graph usage counts separately; derive them from stored rows, not retry-sensitive counters.

Seed the seven entity roots and nine specific relation roots, **plus** `related_to` as the generic relation root. Seed `org` and `location` as aliases for `organization` and `place` (current vocabulary and aliases: `backend/distiller/prompt.go:35–40`, `backend/distiller/distiller.go:321–338`).

Keep `Entity.type` and `Relates.type` as strings (`backend/alaya/internal/ladybug/schema.cypher:39–59`). They reference the registry by immutable storage name and kind. Validate new assignments against accepted types; resolve canonical names and aliases to storage names before writing or matching. Rename never changes the storage name. Keep the existing wire `Entity.type` enum as the seed-root category; add optional `ontology_type` for the precise type on entity reads and search. Relation wire types are already strings (`backend/internal/domain/memory.go:90–116,418–469`; `openspec/specs/alaya-contracts/spec.md:126–143,236–243`).

Add a guarded **v4 → v5** step after legacy metadata handling and any v1 rebuild, before stamping v5 (`backend/alaya/internal/ladybug/legacy_meta.go:12–18,40–57`; `backend/alaya/internal/ladybug/db.go:143–231`). Idempotently seed and register distinct stored names verbatim; nonseed legacy names become retired, readable entries with `legacy` origin, not fabricated definitions. Backfill `Mentions` as below. Do not rewrite records, entity or relationship rows, embeddings, or checkpoints. Before rollout, stop the daemon and test on a private disposable copy: verify the stated 1,049/83/69 counts, compare sorted field digests and checkpoint values, check mention coverage, then reopen twice. Any unexplained delta blocks rollout; restore the backup rather than attempting a downgrade.

## 2. Extraction, validation and promotion

Replace the three-array contract and `mapEntityType` collapse (`backend/distiller/prompt.go:9–23`; `backend/distiller/distiller.go:211–269,319–338`). Append a server-owned contract and registry snapshot to the editable prompt: accepted names, definitions, aliases, parents and a few handcrafted examples. Require a fourth array, `proposed_types: [{kind,name,definition,parent}]`, at most **N=2** distinct proposals/session. During transition, treat an omitted array from an existing prompt override as empty. A type use must name an accepted type/alias or a valid proposal used by this extraction.

Lowercase and trim type names; require ASCII snake_case and bounded name/definition lengths. Require an already accepted same-kind parent; reject cycles and depth **D>3** (roots at depth 0), including on operator edits. Reserve names and aliases across all statuses within a kind. Reject malformed or undeclared types before writes; revalidate against live registry state at commit. Cap accepted types at 128 and pending types at 64 across both kinds; at capacity, use the accepted parent for valid new proposals and surface the quota outcome rather than evicting entries.

A vote requires a distinct host session ID, not a retry or execution ID. Auto-accept at **K=3** matching votes for the normalized name, parent and definition; disagreements stay visible for manual review. User acceptance is immediate after validation. Use the accepted parent until promotion; the threshold-crossing batch may use the new type. No retroactive retyping. `other` remains a protected, deliberate “unclassified” choice, not the default for misspellings. Merge exact aliases through the registry; no fuzzy auto-merges.

The current worker writes observations first, then entities and relationships, then checkpoints; this conflicts with the atomic-session requirement (`backend/distiller/distiller.go:188–236`; `openspec/specs/alaya-distillation/spec.md:87–109`). Add one trusted `ApplyDistillation` seam: validate and commit registry votes, entity upserts, observations/mentions, relationships and success marker in one Ladybug transaction, in that order. Use transaction-scoped helpers, not nested public calls (`backend/alaya/internal/ladybug/db.go:270–295`; `backend/alaya/internal/ladybug/memory_store.go:90–140`). Emit one host-stamped outcome after commit or rollback for the logical batch; specify this boundary in OpenSpec. Invalid extraction counts toward dead-lettering; storage rollback leaves the session retryable.

## 3. Relationships and graph traversal

Today `Connect` checks characters, then creates `other` endpoints on misses. Resolution is ID → normalized name → alias; search separately supports name/alias prefixes (`backend/alaya/kg.go:30–86,177–187`; `backend/alaya/internal/ladybug/kg_store.go:153–235`). Make connect resolve both endpoints before writing; reject missing or ambiguous references. The distiller upserts declared endpoints first, then connects by resolved ID. Revise the explicit create-on-miss contracts (`openspec/specs/alaya-contracts/spec.md:148–156`; `openspec/specs/alaya-tools/spec.md:119–129`).

Relation domain/range are optional entity-type hints, not constraints; descendants fit the hint, and a mismatch alone never drops evidence. Defer symmetric/inverse metadata and inference. `related_to` means an explicitly supported association with no more specific accepted predicate; never substitute it for invalid input. Suppress a new generic edge if the pair already has a specific edge or a generic edge in either direction. Do not delete old edges or invent reciprocal facts.

`resolveMentions` only resolves existing entities; `RecordsMentioning` currently reads arrays, and `Mentions` is declared but unwritten (`backend/alaya/memory.go:297–321`; `backend/alaya/internal/ladybug/memory_store.go:575–609`; `backend/alaya/internal/ladybug/schema.cypher:61–66`). Keep `Memory.entities` as the wire projection. In the same transaction, upsert one `Mentions` edge per record/entity pair on create, merge and revision. Backfill only existing valid pairs from the arrays; report dangling IDs without inventing entities. Keep superseded edges for audit and filter records by status on reads.

The graph lane currently returns direct mentions; `About` reads direct records and neighborhood separately (`backend/alaya/recall.go:33–55`; `backend/alaya/kg.go:124–141`). Switch to edge-backed direct retrieval plus bounded `record → entity → Relates → entity ← record` traversal. For recall, rank direct candidates before one-hop candidates; preserve existing filters. For `About`, preserve the direct `records` page and add `related_records` with the via-entity and edge IDs, honoring requested depth/type filters. Cap fan-out and results, dedupe by record ID, and use deterministic tie-breaks.

## 4. Explainability and operator correction

Add read-only `knowledge_schema` with `kind`, `state`, `limit` and cursor. Return definitions, parents, aliases, status, support/usage counts and decision reason, sorted by `(kind,name,key)`. Update the current seven-tool inventory and binding (`backend/alaya/tools.go:11–21,113–139`; `openspec/specs/alaya-binding/spec.md:10–20`).

Use the same read seam for `GET /api/knowledge/types` and a user-only `PATCH /api/knowledge/types/{key}` with an expected revision and one action. Put **Knowledge types** beside Distillation in Settings → Advanced (`frontend/src/features/settings/advanced/Advanced.svelte:14–16`). Show why a type is pending, accepted, retired or blocked; expose counts and proposal evidence without transcripts.

- **Accept** a valid proposal; **retire** to block new assignments while preserving historical reads. Protect seed roots; block retirement while live children depend on the type.
- **Rename** the canonical name, keeping the old name as an alias and the storage key unchanged.
- **Merge duplicate proposals** into an accepted same-kind type: redirect the unused proposal’s names as aliases, retain its audit trail, and do not transfer votes. Defer merging types already used by the graph; say so in the UI.

Only the daemon mutates the registry. Web and any future CLI/TUI consume generated clients; no CLI/TUI imports of Alaya, distiller or other backend internals outside `internal/apiclient` (`backend/AGENTS.md:68–77`).

## 5. Critique and cuts

1. **Repeated model output is not independent truth.** Reject auto-promotion if replay of representative, operator-labeled sessions promotes synonyms or incompatible meanings, or if wording sensitivity prevents legitimate growth. Keep manual acceptance while recalibrating rather than loosening validation blindly.
2. **Atomicity and migration can lose or duplicate evidence.** Reject on a single injected partial commit, checkpoint drift, duplicate mention, or unexplained copy delta. Keep the transactional boundary; cut UI polish before cutting rollback coverage.
3. **Graph expansion can dilute recall.** Reject neighbor expansion if direct-only golden cases regress or the warm suite exceeds 32 s. Keep direct edge-backed reads; defer extra hops if necessary.

Cut inverse/symmetric inference, relation properties and per-edge evidence, fuzzy matching, used-type merges and bulk reclassification. Do not add a taxonomy editor or CLI command in this slice.

## 6. Implementation tasks and verification

Run Go commands from `backend/` with `CGO_ENABLED=1`; named migration checks are new tests. Use direct `Pass` calls, fake clocks/LLMs and injected failures, never real timer waits. Keep handwritten Go files within the 500-LOC rule and the warm suite within 32 s (`docs/development/go-rules.md:14–20,116–121`).

| # | Task | Verification |
|---|---|---|
| 1 | Write OpenSpec deltas for contracts, tools, binding and distillation | `openspec validate knowledge-ontology --strict` |
| 2 | Define OpenAPI routes/DTOs before handlers; regenerate | `CONTRACT_CHANGE=1 task codegen` |
| 3 | Implement v5 seeds, legacy registration and idempotent backfill | `go test ./alaya/internal/ladybug -run TestOntologyV5` |
| 4 | Prove migration and reopen invariants on operator copy | `ALAYA_MIGRATION_COPY=/path/to/copy go test ./alaya/internal/ladybug -run '^TestOntologyOperatorCopy$' -count=1` |
| 5 | Implement registry validation, votes, quotas and operator transitions | `go test -race ./alaya -run TestOntology` |
| 6 | Render registry into prompts and validate extraction, including overrides | `go test -race ./distiller` |
| 7 | Implement atomic apply; inject rollback and marker/event failures | `task test:alaya:ladybug` |
| 8 | Wire strict endpoints, canonical type filters and fallback checks | `go test -race ./alaya -run 'TestConnect\|TestFindEntities'` |
| 9 | Wire mention writes, revision inheritance and bounded traversal | `task test:alaya:ladybug && task test:alaya:recall` |
| 10 | Add schema tool, generated HTTP handlers and daemon conformance | `task test:backend && task test:conformance` |
| 11 | Add Advanced panel, correction flows and operator docs | `task check:frontend && task test:frontend` |
| 12 | Verify final boundaries, budget and generated contract | `CONTRACT_CHANGE=1 task verify` |