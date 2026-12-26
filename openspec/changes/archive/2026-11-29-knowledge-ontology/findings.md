# Findings — knowledge-ontology

## Research (kept in the change)

- `research-prior-art.md` (gpt-6.1-sol): ontology-as-data, stable ids with
  definitions, propose → verify → promote, three-session eligibility, a
  shallow single-parent taxonomy, conservative aliases, soft relation
  signatures, retrieval-grounded evaluation — with sources.
- `research-design-draft.md` (gpt-6.2-sol): the registry, the fourth
  array, validation and caps, the atomic apply, the surfaces, a
  self-critique — grounded in the code.

## The operator's graph, read raw (the copy proof's histogram)

69 relationships carry 15 distinct labels: 9 seed labels (`part_of` ×21,
`related_to` ×15, `uses` ×11, `created` ×2, `owns` ×2, `member_of` ×2,
`works_on` ×2, `located_in` ×2, `author_of` ×1) and 6 custom ones —
`competes_with` ×3, `operates_in` ×3, and four one-offs (`intervenes_in`,
`sensitive_to`, `pegged_against`, `reports_on`, `ticker_of`). Under D-O3
the custom labels are registered as retired legacy entries for review —
the two real predicates are obvious accepts, the one-offs stay retired or
get retired by the user. Entities: 83 across the seven roots (`other`
×26, `tool` ×19, `organization` ×17, `concept` ×16, `project` ×5).

## G1 — adversarial review of the plan (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "revise before sign-off": 8 P1 / 1 P2 — all taken; the plan got
simpler.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The migration mistook historical usage for approval (verbatim ACCEPTED legacy entries) and left non-seed legacy entities without a root | **Taken**: legacy entries are retired + legacy + a review definition (readable, non-assignable, no manufactured votes); entity names under `other`; invalid strings stay on their rows; the proof prints counts by raw label |
| 2 | P1 | Registry identity underspecified across kinds (a global key PK; `tool` as both an entity and a relation type); the wire change to `Entity.type` was needlessly breaking | **Taken**: identity is `(kind, key)` → `id` "kind:key"; `Entity.type` stays the coarse root, `ontology_type` is the precise key (a new column, backfilled); descendant filters and refinement specified |
| 3 | P1 | One unknown label could dead-letter a sound session (~33% of first outputs at a 2% per-use error rate); proposal reference vs assignment conflicted; an older override's "exactly three fields" would survive | **Taken**: ONE correction completion within the attempt, then a named failure; a pending proposal is a reference (parent until promotion; the crossing batch may assign); ≤ 3 total per session; the authoritative contract appended to BOTH prompt paths |
| 4 | P1 | Promotion conflated incompatible evidence; `UpsertEntityByName` never changes an existing entity's type, so promotion could leave usage at zero | **Taken**: votes match name + parent + definition (the prompt asks for the pending definition verbatim); conflicts are visible and do not count; refused evidence persisted; a narrow refinement (accepted ancestor → named accepted descendant on a fresh mention); never bulk |
| 5 | P1 | The transaction seam and the event rule were not executable as specified (public seams relock; `setMeta` under `d.mu`; "one event per operation" unchanged) | **Taken**: a transaction-scoped path over the locked helpers under `s.mu` once, no nested `ApplyObservations`, a locked marker write; observability MODIFIED: one logical operation → one event |
| 6 | P1 | Quotas and decision explanations were not durable or actionable | **Taken**: D-O12 + a requirement — `accepted_limit` / `pending_limit`, evidence kept, no automatic reconsideration, quota usage on the surface |
| 7 | P1 | The HTTP plan left the plugin boundary and typed conflicts to inference; the mutation guard is not authentication | **Taken**: a narrow `OntologyService` injected from `cmd/zbotd`; typed 409 bodies; the shutdown token pattern |
| 8 | P2 | Scope: relation proposals, the relation write gate and rename could wait; the eighth tool touches both binding requirements and the merged-provider counts | **Taken in part**: relation proposals, the relation gate and rename → slice 3; the eighth tool stays (agent explainability is the point) with its inventory/binding/count updates named in the tasks |
| 9 | P1 | Rollout and verification were not reproducible (`ALAYA_MIGRATION_COPY` undefined; registration on every open; no newer-schema refusal; plain `task verify`) | **Taken**: the gate order; the env var defined; registration guarded by version (and by an intermediate-shape check); newer schemas refused; `CONTRACT_CHANGE=1 task verify` |

## Found in flight

- The dev stack's live-reload rebuilt the daemon with an INTERMEDIATE v5
  shape (keyed by `key`, legacy entries accepted) while the stack was up,
  and it opened the operator's database. The open now detects that shape
  and recreates the registry tables (they held seed and legacy rows only
  — never user data), then seeds and registers under the final rules. The
  copy proof on a fresh copy of the live database passed after the fix.

## Found while implementing (after G1)

- **The dev stack's live-reload rebuilt the daemon with an INTERMEDIATE
  v5 shape** (the registry keyed by `key`, legacy entries accepted) while
  the stack was still up, and it opened the operator's database. The open
  now detects that shape and recreates the registry tables — they held
  seed and legacy rows only, never user data — then seeds and registers
  under the final rules. The copy proof on a fresh copy passed afterwards.
- **A MATCH that finds nothing makes CREATE a silent no-op in
  LadybugDB**: a relationship to a missing entity would have vanished
  without a word inside the batch. The driver's locked connect now
  verifies both endpoints and fails the batch (rollback) — the real
  driver's rollback test uses exactly that failure.
- **Proposal evaluation must not write.** The first draft recorded votes
  during preparation (reads), which would have left a vote behind when an
  undeclared type refused the batch before its transaction. Preparation
  is now pure: the batch carries the registry writes (votes, new pending
  rows, promotions) and the driver commits them with everything else.
- **A session's latest proposal wins** (MERGE keeps the first → SET): a
  corrected retry must be able to vote.
- **`UpsertEntity` naming only the root means exactly that root**: the
  first draft resolved an empty precise type to `other` — a caller that
  says `organization` got `other`. The precise type defaults to the
  named root's own type.
- **Refused evidence for a type that never got a row is stored but not
  listable through GetType** (no type row to attach it to); the batch's
  outcome account reports it to the distiller's log. Recorded for slice 3
  (a "refused proposals" listing on the card).
- **The registry's first real look at the operator's graph** (corrected
  by the G2 rerun's asserted inventory): 16 distinct relation labels across
  69 relationships — 9 seed labels and **7** custom ones (`competes_with`
  ×3, `operates_in` ×3, and five one-offs `sensitive_to`, `ticker_of`,
  `intervenes_in`, `reports_on`, `pegged_against`), now registered as
  retired legacy entries for the operator's review; the 83 entities carry
  five seed labels only (`tool` 19, `organization` 17, `concept` 16,
  `project` 5, `other` 26). 17 roots + 7 legacy = the 24 the copy proof
  asserts (the earlier "15 / 6" was a hand count that missed `ticker_of`).
- **G2 found seven P1s and two P2s in the first implementation**; every
  one is folded in — the table below. The two that changed the design's
  letter: the failed-attempt marker is retryable (a malformed first
  response no longer dead-letters a sound session), and the accepted-cap
  block is a persisted row a later vote cannot override.

## G2 — Definition-of-Done review (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready for sign-off": 7 P1 / 2 P2 — all folded in before the
sign-off; every fix has a test.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | A failed-attempt marker made every later commit impossible: the worker retries `attempts > 0 && !dead` but the service and both drivers refused ANY marker as "already distilled" | **Taken**: `DistilledLocked` returns `(marked, attempts, dead)`; refuse only `marked && (attempts == 0 || dead)`; commit replaces the failed marker. `TestApplyDistillationFailedAttemptIsRetryable` (both drivers) |
| 2 | P1 | The crossing (third) vote could not assign its promoted type (types checked before `Accepts`), and the registry could move between preparation and commit (`s.mu` released; `storeSnapshot()` nil in the gap) | **Taken**: `s.mu` held through preparation AND the driver commit (event after the unlock); both drivers apply `Accepts` before entity upserts and check assignability inside `upsertEntityLocked`. `TestThirdVoteAssignsThePromotedType` |
| 3 | P1 | Entity safeguards unenforced: a refused proposal with no ancestor fell back to `other`; a retired precise type was overwritten by a mention; `kind: relation` proposals could promote | **Taken**: `Omit` (the dependents are omitted and reported), an existing retired precise type is preserved, relation proposals refused at the boundary with a named reason. `TestApplyDistillationSafeguards` |
| 4 | P1 | Quota/refusal evidence did not reach the operator: the accepted-cap block was transient (a later vote auto-promoted), a count error bypassed the cap, the worker discarded the outcome, the card showed no usage/evidence and replaced the daemon's 409 text | **Taken**: the block is a persisted `accepted_limit` row (sticky; `BlockedAtAcceptedLimit()`), count errors refuse, `logBatch` logs every line, the card shows `n of 128 · m of 64`, the detail's proposals (incl. "the registry" row) and the daemon's message verbatim. `TestAcceptedCapBlockIsPersisted`; Playwright ×3 |
| 5 | P1 | "Atomic" was not what the tests proved: skipped relationships and lookup errors were silent; the fourth proposal vanished; the fake mutated shared pointers and ignored dangling endpoints; rollback tests started empty | **Taken**: skipped relationships (dangling/self/bad verb) and excess proposals reported, `endpointID` returns an error, fake is copy-on-write and fails dangling endpoints, `TestRollbackPreservesSeededState` seeds entity + record + relationship |
| 6 | P1 | The migration guard compared versions lexically AFTER writes; the copy proof migrated the supplied path in place, hashed selected fields, keyed labels by bare name, never asserted the count; the 24-vs-23 count was unexplained | **Taken**: `schemaNumber` refuses a newer version before any write (`TestOntologyVersionGuardAndIntermediateShape`: v10 refused, the intermediate shape recreated); the proof clones to a temp dir, digests contributions + markers + AlayaMeta, asserts the kind-qualified inventory on both opens, the registry count (17 + 7), every legacy row's status and sentence, the explicit `IS NULL` backfill; the seventh label was `ticker_of` (above) |
| 7 | P1 | The frontend transport bypassed the generated-client boundary (no `${BASE}`, no `Accept`, bare `Error`s); the card could not send a bearer; the server lacked the shutdown endpoint's exposed-bind protection | **Taken**: the three calls use the shared transport (`getJSON` / `callOperation`), routes are `satisfies keyof paths`; token-backed browser mutation is NOT supported by design — the card explains a 401/403 and the Playwright test proves it; the server refuses the PATCH on an exposed bind with no token (`token_required`, `TestKnowledgeTypesDecisionOnAnExposedBindWithoutAToken`) |
| 8 | P2 | Precise types and affected ids vanished on secondary reads: the prefixed neighborhood projection omitted `ontology_type`; `affected_ids` held names/labels, not committed ids | **Taken**: `entityColsPrefixed` carries `ent_ontology_type`; the success event carries committed record + entity ids and relationship labels (`TestSuccessEventCarriesCommittedIDs`) |
| 9 | P2 | Clean-code and evidence: duplicated seed data, parallel upsert paths, the uncalled rename implementation, the no-op `parentKey`, `TypeKey`, the legacy definition promising an acceptance the service refused, docs claiming seven tools / `Entity.root` / `{key}` / rename, overstated checkboxes (1.1, 4.1, 5.2, 5.3) | **Taken**: `SeedTypes()` is the one list; locked/public upsert share `upsertEntityLocked`; rename + `parentKey` removed; `TypeID`; accept applies to a retired name (the promise is real — service test + Playwright); proposal, AGENTS, cli.md and the four task lines corrected; proposal order deterministic (`created_at, session_id`; stable sort) |

## G2b — confirmation review of the G2 fold-in (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 8 P1 / 3 P2 on the fold-in — all folded in turn,
each with a test that fails without the fix. The one that mattered most:
the copy proof's whole-node digest had been vacuous (a typed `lbug.Node`
is not a `map[string]any`), so "digest identical" proved less than it
claimed — it now hashes every field of every Memory (embeddings
included), Entity (minus the one intended write), Relates with both
endpoints, Contribution and AlayaMeta row (minus the version).

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The newer-schema guard ran AFTER the legacy meta rename, the DDL and the dimension write; the test started from an initialized v5 and checked only the error | **Taken**: `versionAtOpen` reads the marker right after the meta rename and refuses numerically BEFORE any DDL or write; the test builds a RAW v10 fixture (only the meta table) and asserts Memory absent, no dimension written, the version untouched |
| 2 | P1 | The copy proof hashed the version it changes, contributions by id only, no edge endpoints/provenance, legacy status only for tagged rows — and (found while fixing) its node digest was vacuous | **Taken**: full-field digest per table (a mismatch names its table); the synthetic v4 test now drops the registry tables AND `ontology_type` (the real `ALTER ADD` + backfill runs) and compares; the operator copy asserts its starting version (4 or 5), the kind-qualified inventory on both opens, and each expected legacy id directly (retired, legacy, the review sentence); invalid stored labels (one empty `type`) are logged as left on their rows |
| 3 | P1 | Preparation read the marker through the lock-bypassing `DistilledLocked`; CREATE rows were not revalidated after promotions | **Taken**: `Distilled` (driver-locking) in preparation, `DistilledLocked` kept in the transaction; both drivers recheck a NEW row's type after `Accepts`. `TestPreparedBatchRefusedAfterRetirement` (prepare → retire on the driver → commit refused, nothing persists) |
| 4 | P1 | Re-acceptance checked status and cap only (retire child, retire parent, re-accept child; a legacy `org` shadowing the seed alias `org`) | **Taken**: `checkAcceptableLocked` — accepted ancestor chain, no key/name/alias collision; `TestReacceptanceKeepsTheHierarchy` (both refusals, then the ordered recovery) |
| 5 | P1 | An omitted entity that already existed could still receive links (relationship/observation lookup resolved it) | **Taken**: `omittedIDs` gate relationships; `dropOmittedMentions` strips them from prepared observations; both dropped links reported. The safeguards test seeds the entity and asserts row untouched, no edge, no mention |
| 6 | P1 | The fourth proposal was silent in the worker (sliced before the report) and the service committed it | **Taken**: the cap enforced at ONE boundary — the service refuses the fourth+ by name, no vote, dependents omitted and reported; the distiller passes the array through. `TestProposalCapIsEnforcedByTheService` + `TestFourthProposalIsRefusedAndLogged` (stored votes and the operator log) |
| 7 | P1 | The fake's rollback leaked a promotion (the status mutation was in place on a snapshot pointer) | **Taken**: copy-on-write in `setOntologyStatusLocked`; `TestFailedCrossingVotePreservesTheType` |
| 8 | P1 | `403 token_required` and retired-name acceptance were not in the contract | **Taken**: OpenAPI (summary, description, the 403 Error response) → `CONTRACT_CHANGE=1 task codegen` (both clients); the 403 exercised through the generated client in the server test |
| 9 | P2 | Event ids compared with the outcome's own list; no real-driver neighborhood assertion for a precise type | **Taken**: the event's ids compared with ids read back from the store (entities, records, edges); `TestThirdVoteAssignsThePromotedType` asserts the neighbor's precise type through `Neighborhood` on both drivers |
| 10 | P2 | Cleanup claim overstated: the rename remained, both public upserts duplicated the locked path, the fake's "stable" sort started from a map | **Taken**: rename removed; `UpsertEntityByName` delegates to `upsertEntityLocked` on both drivers; proposals ordered by (`created_at`, `session_id`) — a total order |
| 11 | P2 | PATCH answers shown as success unvalidated; a malformed 409 read as "unreachable"; 401 and every 403 shared one hint | **Taken**: `decideKnowledgeType` returns a discriminated result (a 200 must be a type row; a 409 must carry a code; 401 / 403 `token_required` → `KnowledgeTypeTokenRequired` with its status); the card gives each its hint. Playwright: 401, 403, a malformed 200, a code-less 409 |

## G2c — confirmation review of the G2b fold-in (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 5 P1 / 3 P2 (groups) — all folded in with tests.
Confirmed fixed at G2c: the lock-bypassing marker read (#3), the fake's
promotion leak (#7), the 403 + retired acceptance in the contract (#8),
the event ids and the real-driver neighborhood precise type (#9), the
cap owned by the service for distinct proposals (#6), the cleanup (#10).

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The newer-schema refusal ran AFTER the legacy meta rename/carry (which merges rows and drops tables) | **Taken**: `effectiveVersionAtOpen` reads the marker from EVERY meta table that exists (current and legacy names, read-only; the highest wins) BEFORE the rename; `TestNewerSchemaUnderALegacyNameIsRefusedUntouched` (a raw fixture under the newer legacy meta-table name with a marker row: refused, 2 rows untouched, no current meta table, no Memory) in the rename seam file |
| 2 | P1 | The synthetic "v4" fixture emptied the registry tables instead of dropping them; the operator copy proves the intermediate-v5 repair, not v4 migration | **Taken**: `DROP TABLE TypeProposal`/`OntologyType` + `ALTER TABLE Entity DROP ontology_type`, the starting shape asserted raw (the probes must fail; version 4), then the full-field digest across the migration; the sign-off reports the operator v5 result separately from the synthetic v4 proof |
| 3 | P1 | An alias, id or alternate spelling could still link to an omitted entity (relationships gated by raw names; a second declaration bumped the row) | **Taken**: relationships gated on the resolved ids too; a declaration resolving to an omitted id is skipped and reported; the safeguards test uses the alias "giz" everywhere (no edge, no mention, no bump) |
| 4 | P1 | The new re-acceptance refusals were `ErrInvalidInput` → HTTP 400, against the typed-409 contract | **Taken**: contract-first — `ancestor_not_accepted`, `name_collision` added to `KnowledgeTypeConflict.code` (CONTRACT_CHANGE=1 codegen, both clients); `checkAcceptableLocked` returns typed refusals with the revision; the service test asserts the codes; `TestKnowledgeTypesAcceptanceBlockersAreTyped409s` through the generated client; the collision check uses the resolver's fields and normalization (key + aliases) |
| 5 | P1 | A typed upsert by an existing entity ID could CREATE a duplicate (the shared helper looked up by name/alias only) | **Taken**: `EntityUpsert.ID` — the service hands the driver the resolved row's id and canonical name; both drivers' locked upsert looks the id up FIRST; `TestTypedUpsertByIDOrAliasBumpsTheRow` (id, alias, upper-case alias: the same row, one entity) |
| 6 | P2 | Proof hardening: `fmt.Sprint` digest ambiguity; no marker-lock entry test; no equal-timestamp order test | **Taken in part**: the digest encodes every value as JSON (lists/strings/times unambiguous) and the copy proof now asserts it is mutation-sensitive (one changed record field must move it); `TestProposalOrderIsTotal` (fake: equal stamps, session-id tie-break). Not done: a lock-entry regression test for `Distilled` — the transaction's `DistilledLocked` recheck makes the lock an efficiency/consistency property, not a correctness one; recorded |
| 7 | P2 | The collision check omitted canonical names / normalization; the cap report counted the raw array length | **Taken**: key + aliases, normalized as the resolver; the aggregate line counts distinct entries actually refused (`cappedProposals`) |
| 8 | P2 | PATCH validation: an ID-only 200 passed as a type; conflict codes not checked against the enum | **Taken**: the row must be THE decided type (id match) with every field the card shows (kind, key, name, definition, aliases, parent_key, status, origin, revision, support, usage); a 409 must carry an enum code and a string message; Playwright: an ID-only 200 fixture added |

## G2d — confirmation review of the G2c fold-in (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": ONE new P1 (the others confirmed fixed) + 3 P2
groups — folded in.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | `effectiveVersionAtOpen`'s HIGHEST marker was right for refusing a newer database but wrong for choosing the migration: a genuine v4 shape with the current marker at 4 and a stale legacy marker at 5 would skip seeding and the backfill and be stamped v5 | **Taken**: the highest marker refuses only; after the rename/carry the migration reads the SURVIVING current marker (`versionAtOpen`). `TestStaleLegacyMarkerDoesNotSkipTheMigration` (v4 shape + a stale legacy table: seeded, backfilled, the marker row carried, stamped 5, the legacy table dropped) — in the rename seam file |
| 2 | P2 | Collision parity: canonical `Name` omitted; lower/trim instead of the resolver's normalization | **Taken**: `typeRefs(key, name, aliases)` with the resolver's exact rule (NFC + whitespace normalization, lower-cased); a canonical-name collision test (`Organization` vs the seed's name) |
| 3 | P2 | The cap count parsed refusal prose | **Taken**: a structured `Capped` verdict; the test sends a duplicate (never counted) and a bad-parent proposal whose text contains the phrase (never counted): the aggregate names the two distinct entries |
| 4 | P2 | Proof gaps: no formerly ambiguous list pair in the mutation check; the two-row order test could pass by chance; PATCH tests lacked a complete wrong-ID row and an unknown 409 code | **Taken**: `['x','y']` vs `['x|y']` must hash differently (the probes run through raw connections — a second connection can read an older snapshot than a live writer, recorded in the driver's AGENTS); the comparator `proposalLess` pinned both ways; both PATCH fixtures added. Still deferred: the `Distilled` lock-entry regression test |

## G2e — confirmation review of the G2d fold-in (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict **"ready for sign-off"** — no P0/P1; 4 P2s, all folded:

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P2 | Collision parity not exact: blanks compared, keys normalized instead of verbatim, `EqualFold` vs lower-casing (`σ`/`ς`); the canonical-name fixture was absent | **Taken**: ONE rule in a new leaf package `internal/typeref` (`Normalize`, `Matches`) used by the service's collision check AND both drivers' resolvers (domain stays stdlib-pure; textutil stays one function); blanks excluded; the fake carries a distinct canonical name for the fixture (the store sets Name = Key until rename, slice 3 — the real-driver branch asserts no collision) |
| 2 | P2 | The collision scan's limit 1000 fell back to 100, below the accepted cap of 128 | **Taken**: `domain.MaxAcceptedTypes` |
| 3 | P2 | The comparator was still inline; the two-row order test could pass by chance | **Taken**: `proposalLess` extracted and pinned both ways (equal stamps → session id; earlier stamp first) |
| 4 | P2 | The list probe did not catch the old encoding (`[x y]` was the ambiguity) | **Taken**: `['x','y']` vs `['x y']` must hash differently |

## G2f — final confirmation (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict **"ready for sign-off"** — no P0/P1; 3 non-blocking P2s, folded:
the resolver test now pins the two regressions it missed (the ς/σ fold
via `Normalize("ος")` vs `οσ`; a mixed-case STORED key is not matched),
the comparator test gives the earlier stamp the larger session id (a
session-only comparator fails), and the stale helper names in comments
and findings are the real `typeref.Normalize`/`typeref.Matches`.
