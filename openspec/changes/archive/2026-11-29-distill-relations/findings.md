# Findings — distill-relations

## Research (kept in the change)

`research-prior-art.md` (researcher on gpt-6.1-sol, 2026-11-30): the prior
art's lesson — GraphRAG's `text_unit_ids` and summed weights (corroboration,
not probability), Graphiti's episodic edges with validity (deferred here),
LlamaIndex/LangChain strict vs guided extraction (prompts do not enforce;
validate at preparation AND commit), Wikidata/ConceptNet/DBpedia (a shallow
single-parent registry as governance, symmetry as an operator flag, no
inferred inverses), the W3C n-ary pattern (a contribution ledger beside the
edge, not reified facts), calibration research (verbalized confidence is
overconfident; self-consistency is not independent evidence). Two repository
findings the design fixes: the `endpointID` store-wide bypass of the
declared-only rule, and the undeduplicated convergence on repeated connects.

## G1 — adversarial review of the plan (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "revise before apply": 10 P1 / 2 P2 — all taken; the plan got
smaller (symmetry deferred) and more exact.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | Evidence indices could silently point at the wrong record: the parser caps observations at 20 and compacts invalid entries; an identical replay returns `Merged` with a nil op | **Taken**: citations are ORIGINAL slots preserved through parsing (capped/invalid = unusable); a slot maps to an active record id only for created/merged/ignored_duplicate outcomes of this batch; fixtures for a hole, index 20, a superseded citation, a no-op replay |
| 2 | P1 | The ledger key (basis + record ids) contradicted "one unit per edge per session"; `ConvergeConfidence` does not deduplicate | **Taken**: distilled units keyed by edge + session, agent units by edge + execution (none without one — no convergence); same-batch citations fold with the strongest basis; the identity check BEFORE convergence inside the transaction; the agent `confidence` argument ignored |
| 3 | P1 | Pending, retired and undeclared were not distinct at the gate; the overlay was discarded before verbs; a retired requested key could fall back; the correction got one untyped list | **Taken**: the kinded preflight; pending usable only with its matching proposal in the current extraction; retired refused by name; both drivers recheck the effective key after `b.Accepts` (D-R2a) |
| 4 | P1 | An id-membership allowlist cannot detect ambiguous aliases (`LIMIT 1`); the pending map indexed names only | **Taken**: the two-pass declaration resolver with a batch-local id/name/alias index and collision refusal; omitted ids subtracted under every spelling; resolved ids carried into the upserts |
| 5 | P1 | `Connect` created endpoints before the edge (a later failure orphans one); the event reported only the edge id | **Taken**: one transaction for endpoints + edge + contribution; the event's affected ids = edge + committed endpoint ids (none on failure); the tool result carries ids/names and the accepted choices |
| 6 | P1 | Symmetry would create a second edge beside a legacy reverse one; arrows render from stored orientation | **Taken (deferred)**: no symmetry in this slice — a follow-up with its own migration question |
| 7 | P1 | Required response fields lacked a total mapping (`unregistered`, legacy support, empty sessions) and the ledger list lacked a bound; `/api/knowledge/relationships` was not a browse prefix | **Taken**: `type_status` incl. `unregistered`; the basis mix incl. `unrecorded`; support = distinct non-empty sessions ∪ the creating provenance; contributions bounded (newest first, `truncated`), records hydrated with status (superseded = historical); the prefix added |
| 8 | P1 | The deltas kept contradictory requirements ("open vocabulary", "a relation proposal is refused") and the promotion scenario reused a retired key | **Taken**: "Type promotion by evidence" REMOVED + re-added with the full set under a new name; the relationship object says "a registry relation key"; promotion uses a NEW key (`hangs_out_with`); legacy labels stay retired (no manufactured proposals); a frequent-retired-verb fixture |
| 9 | P1 | The release gate could pass without testing an unsupported write; the real cases sat in `distiller`, outside the real-driver task | **Taken**: fixtures frozen BEFORE the prompt changes with hand-adjudicated expected edges and evidence ids, positive controls and malformed affirmative inputs; structural vs semantic; the transactional and replay cases (the same batch twice at the DRIVER level, below the marker) in `task test:alaya:ladybug` |
| 10 | P1 | The v6 DDL (a Boolean default, a secondary index) was unproven on the pinned driver; a MATCH-dependent create can silently no-op | **Taken**: DDL proven first; a derived string PK; the contribution write MATCHes the edge (an orphan impossible, detected by read-back); the index attempted with a named bounded fallback; the clone proof extended (precise types, zero contributions, no-op re-run, reopen twice) |
| 11 | P2 | The inspector's announcement and navigation ownership | **Taken**: `aria-pressed` chips; a SHORT persistent status element (not the whole inspector live); stale detail requests cancelled; the registry link via an app callback; a rapid-selection keyboard test |
| 12 | P2 | "Plan the shave" was not a budget plan | **Taken (D-R12)**: warm per-package timings before/after; the real-driver cases out of the budget; the fixture reused; summaries batched; the regression removed before G2 if the suite exceeds 32 s |

## G1b — confirmation of the revised plan (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "revise before apply": 6 P1 / 4 P2 — all folded before the work.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The preflight order was not explicit (today the overlay is discarded and the entity check returns first) | **Taken (D-R2a)**: `applyProposalsLocked` read-only with overlay AND verdicts retained → the kinded collection of both label sets → only then the loops; a crossing promotion uses the promoted key |
| 2 | P1 | The public `Connect` path had no driver transaction of its own (`resolveOrCreate` uses `s.store`) | **Taken (D-R5)**: a standalone `ConnectObserved` owning its own `withTx` with transaction-local helpers only; `Connect` emits after commit or rollback |
| 3 | P1 | Pass 1 did not reject ambiguity among EXISTING rows (canonical-name hit before aliases; aliases `LIMIT 1`) | **Taken (D-R3)**: distinct stored claimants collected for every spelling; two or more ids refuse the batch even when one is declared; the canonical-name/other-row-alias fixture |
| 4 | P1 | The contribution write matched a relationship table as a node pattern | **Taken**: `MATCH ()-[r:Relates {id: $rel}]->() CREATE (c …)` with the read-back count — PROVEN by the engine probe along with: no secondary index (the bounded scan is the lookup), a duplicate PK is a runtime error, `IF NOT EXISTS` idempotent, `STRING[]` round-trips |
| 5 | P1 | Two normative paragraphs still said "open vocabulary"/"free snake_case"; the proposal still seeded symmetry | **Taken**: new writes use a registry relation key, stored labels grandfathered on reads; every symmetry remnant removed |
| 6 | P1 | Retired-verb failure semantics were contradictory (preserve observations vs fail the session) | **Taken (D-R2b)**: the first retired verb enters the one correction; the corrected output commits without the edge, or the attempt fails by name if the verb repeats; fixtures assert both |
| 7 | P2 | The hydrated-record cutoff was not deterministic | **Taken**: ties by contribution id, record ids sorted, the first 50 distinct ids in page order |
| 8 | P2 | The status mapping (retired vs unregistered) and the absent definition | **Taken**: by the STORED key regardless of status; absent → `unregistered`, empty definition; the requested type shown separately |
| 9 | P2 | The baseline sat in group 6 and the gate prints only the total | **Taken**: task 0.0 captures `task budget:backend` AND the warm per-package `go test` timings before any work |
| 10 | P2 | The no-execution wording said "none" where a unit is required | **Taken**: one non-deduplicated unit per call, no confidence increase — consistent everywhere |

## Budget baseline (task 0.0, before any work; 2026-11-30; stack running, warm)

`task budget:backend`: suite total **29.6 s** (per-pkg sum, wall 7 s). Warm
`go test -count=1 ./...` per package (s): providers 4.85, wardtools 4.25,
server 3.63, registry 3.62, recalleval 2.86, engine/eino 2.25, mcpclient
2.04, chat 1.62, hooks 1.06, ladybug 0.84, domain 0.45, cmd/zbot 0.40,
eventbus 0.33, alaya 0.20 (the rest < 0.2). This slice's budgeted
additions land in alaya (the governance fixtures, fake driver) and server
(the detail handler) — the real-driver cases go to `task test:alaya:ladybug`.

## Budget after the work (task 6.1; stack running, warm; 2026-11-30)

`task budget:backend`: suite total **29.4 s** (baseline 29.6 s — within
noise, under the 32 s line). Warm `go test -count=1 ./...` per package (s):
providers 4.87, wardtools 4.24, registry 3.82, server 3.67, recalleval 2.74,
engine/eino 2.28 — the relation fixtures run on the fake driver in `alaya`
and `distiller` (0.2 s / 1.1 s), the transactional cases in
`task test:alaya:ladybug` (outside the budget). No shave was needed.

## G2 — Definition-of-Done review of the implementation (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 7 P1 / 5 P2 — all folded; each fix has a test.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | A connect WITHOUT an execution deduplicated (the unit id hashed the zero CreatedAt) and converged | **Taken**: the unit is stamped before its id; a call without an execution gets a unique per-call id, is appended and never converges — `TestConnectGate` (two no-execution calls on an existing edge, both drivers) |
| 2 | P1 | A refused or conflicting relation proposal could authorize an edge (any accepted `Usable`); retired and undeclared verbs collapsed into one list | **Taken**: the overlay and verdicts are retained; a pending verb is usable only through a VALID vote (`Refusal == ""`), the crossing batch by `overlay.accepted`; retired verbs travel in `UndeclaredTypes.Retired` and the correction names them as retired — `TestRefusedProposalNeverAuthorizesAVerb`, `TestRetiredVerbNeverFallsBack`, `TestRetiredVerbCorrectionOutcomes` |
| 3 | P1 | The declaration index kept only the first owner of a spelling (two new declarations sharing an alias passed); existing ids went into `pending` but not into the upsert (a declaration by id could be re-resolved as a new name) | **Taken**: pass 1 indexes normalized spellings per owner and refuses shared aliases; pass 2 refuses any claimant that is not the declaration's own row; `EntityUpsert.ID` carries the resolved id — `TestDeclarationResolver` (shared new alias; declaration by id bumps the row, no new entity) |
| 4 | P1 | Malformed evidence could become a stored assertion (`[null]` → `[0]`); any basis except `inferred` was accepted; a fold lost the pending attribution | **Taken**: slots decode as raw JSON — null/non-integer → unusable; an affirmative edge needs `stated` or `implied`; a fold keeps `requested_type` — fixtures `capped-citation-is-unusable`, `duplicate-citation-counts-once`; `TestSupersededCitationIsUnusable` |
| 5 | P1 | The agent event carried only the edge id (Dispatch's event, not ConnectReporting's) | **Taken**: `ConnectResult.CommittedIDs` feeds Dispatch's event (edge + created endpoints; none after a failure) — `TestConnectEventCarriesCommittedIDs` |
| 6 | P1 | The migration proof queried the absent ledger before the step and required precise = root (not unchanged) | **Taken**: an absent ledger is tolerated as empty; the precise type is hashed when the column exists and dropped on both sides otherwise; a NON-ROOT precise type planted before the step survives; the v4 backfill check kept for v4 copies |
| 7 | P1 | The harness never asserted the evidence (`RecordsCited` decoded, unused); the real-driver rollback did not check edges and units | **Taken**: the expected evidence CONTENTS are compared by id against independently read records (the union of the units' records, exactly); capped, duplicate and superseded citation cases; both retired-correction outcomes; the real-driver rollback asserts no edge and no unit survive, and a successful batch leaves the edge with its unit |
| 8 | P2 | Work never received the connect result for its label | **Taken**: every call is described WITH its matched outcome — the created endpoints on the label (test) |
| 9 | P2 | `selectedRow` was set only by ArrowRight; the stale-response test waited for the first answer | **Taken**: the row is set on every chip activation; the test HOLDS the first answer, re-selects by keyboard, releases — the late answer never renders; `unregistered` and axe covered |
| 10 | P2 | The proposed badge could not describe the pending-under-parent case; "Open session" only for distilled contributions | **Taken**: attribution per contribution ("requested X, recorded under Y"); the session action for any resolvable contribution |
| 11 | P2 | The summary query materialized the whole ledger | **Taken**: aggregated in the database (distinct sessions and first/last per edge; basis counts per edge); the bounded scan stays for the detail |
| 12 | P2 | Test helpers widened the production surface; the driver AGENTS said schema 5; the signoff's unit wording | **Taken**: `GraphEdges`/`RelationshipContributions`/`EntityByReference` removed — the harness reads through the dossier and the detail; AGENTS updated; the signoff reconciled |

Also found while folding: the fake driver's `Neighborhood` returned only
ONE edge per neighbour pair (parallel verbs dropped) — it now mirrors the
real driver (every edge, nodes deduped).

## G2b — confirmation of the G2 fold (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 8 of 12 confirmed fixed, 4 partial, 5 new P1 / 3 P2 — all folded.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | JSON `null` still decoded to slot 0 (`Unmarshal(null, &int)` leaves the zero value) | **Taken**: slots decode as `*int`, nil is unusable — fixture `null-citation-is-unusable` (only citation null → no edge, reported) |
| 2 | P1 | The clone proof could not run on a genuine v4 copy (it planted `ontology_type` before the column existed) | **Taken**: the plant happens only when the raw copy has the column; the same digest rule on both sides; the proof now ALSO runs on a synthetic v4 fixture on every run (`TestOntologyCopyProofOnAV4Fixture`) |
| 3 | P1 | The ledger's rollback was proven by a filtered read that could match nothing | **Taken**: `ladybug.TestApplyDistillationLedgerRollsBack` — unfiltered ledger, edge and entity-bump counts, no marker; a good batch leaves exactly one unit |
| 4 | P1 (new) | A sessionless unit's `""` counted as a session on the real driver | **Taken**: the aggregate counts distinct NON-EMPTY sessions (basis and timestamps keep the unit) — `TestSessionlessUnitsAreNotSessions` (both drivers) |
| 5 | P1 (new) | The declaration index probed only the first raw spelling per normalized key (the store only trims/lowercases) | **Taken**: every raw spelling is probed — `TestDeclarationResolverProbesEverySpelling` (a stored row claiming `x y` refuses a declaration written `x  y`) |
| 6 | P2 | The fake's `Neighborhood` repeated an edge met again at a later hop | **Taken**: an edge-id set, nodes deduped (the real driver's rule) |
| 7 | P2 | The summary did one lookup per edge for the creator session | **Taken**: one batched lookup (a relationship table is never a node pattern — found by the real driver) |
| 8 | P2 | The inspector fixes and the dropped-retired-verb success were not pinned | **Taken**: a VISIBLE `unregistered` edge, a contribution with `requested_type` from a known agent session, Open session count 2, a click-only selection returning focus; the retired-verb drop requires a PRESENT success marker |

Also found while folding: `basis` other than stated/implied is reported as skipped
(fixture `invalid-basis-is-skipped`); a direct citation beside a pending one keeps
the pending attribution on its own unit (fixture `direct-then-pending-attribution`).

## G2c — confirmation of the G2b fold (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 8 of 8 G2b findings confirmed fixed (two as verification gaps), 2 P1 / 3 P2 — all folded.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The ledger rollback test's failing edge failed validation BEFORE any write — nothing to roll back | **Taken**: one batch writes a valid edge with its unit FIRST, then the dangling edge; the unfiltered counts, the restored bumps, no marker; the corrected batch leaves one unit |
| 2 | P1 (new) | The synthetic v4 fixture kept the v6 ledger table, and the proof accepted a missing ledger afterwards (a zero count reads the same as an absent table) | **Taken**: the fixture drops `RelationshipContribution` and asserts its absence raw; the migrated database must HAVE the table, empty |
| 3 | P2 | The fake's Neighborhood dedup had no regression assertion | **Taken**: a parallel verb beside the first; depth two lists three edges, each once (`edgeIDs`) |
| 4 | P2 | The inspector test primed the row by keyboard before the click check and ran axe after closing | **Taken**: axe runs while the inspector is OPEN; Escape from inside the inspector returns focus to the row; a fresh click-only selection on another entity (click row, click chip, Escape) returns focus to its row |
| 5 | P2 | The pending attribution was accepted on either unit | **Taken**: `requested_session` pins it to that session's unit alone (the direct session's unit carries none) |

## G2d — confirmation of the G2c fold (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict **"ready for sign-off"**: all five G2c findings confirmed (two as
partial test proofs), 3 P2 test gaps — folded before closing.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P2 | `edgeIDs` discarded duplicates, so removing the fake's dedup still passed | **Taken**: the raw count AND the distinct ids at both depths |
| 2 | P2 | The click-only leg ran after a keyboard selection had primed the same row | **Taken**: the click-only leg runs FIRST (no keyboard before it; `selectedRow` starts at −1, so without the click setting it Escape focuses nothing); Escape from the Close button |
| 3 | P2 | The direct session's unit could still carry a DIFFERENT non-empty requested type | **Taken**: the exact expected string per unit (`hangs_out_with` on d2, empty elsewhere) |
