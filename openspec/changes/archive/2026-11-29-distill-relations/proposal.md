# Proposal: distill-relations — edges the operator can trust

## Intent

The knowledge graph's **relationships** are today the least trustworthy
part of Alaya: an edge is a bare triple `(from, to, type)` with a
converged confidence and one provenance — no evidence (which records or
sessions support it), no epistemic status (stated, implied or inferred),
no relation vocabulary beyond the ten seed verbs (an undeclared verb from
the distiller is skipped; the agent's `knowledge_connect` accepts any
snake_case verb and creates `other` entities on a name miss; the operator's
graph carries 69 relationships over 16 labels, 7 of them retired for
review), and a spec/code gap — a relationship whose endpoint exists in the
store but is not a declared entity of the extraction is accepted
(`endpointID` resolves any entity first), against "declared entities of
this extraction". Repeats converge confidence with no deduplication, so a
retry or an agent echo manufactures confidence.

This slice makes relationships **auditable**: relation types proposed and
gated by the registry with the same evidence model as entity types; a
write gate for the agent tool; declared-only endpoints (the gap closed);
every distilled edge backed by at least one distilled observation and
recorded as a **contribution** (who, from which session, on which records,
on what basis); replay-safe corroboration; a relationship **inspector**
in the Memory view; and a frozen governance
fixture set that proves the rules without a model. Research:
`research-prior-art.md` (gpt-6.1-sol): the prior art's lesson is "closed at
write, proposal-open, with an auditable contribution ledger — repeated
extraction is corroboration, not calibrated probability".

## What changes

- **Relation types in the registry's proposal loop**: `kind: relation`
  proposals are evaluated like entity proposals (votes match name +
  parent + definition, the third DISTINCT session promotes, caps shared,
  retire/re-accept with revalidation); pending, retired and undeclared are
  three distinct verdicts at a kinded gate — a pending relation type is
  usable only with its matching proposal in the current extraction, and
  its occurrence is written under its verified accepted parent with the
  requested key recorded on the contribution (never relabelled); a retired
  key is refused by name and never falls back; legacy labels stay retired
  (the operator's seven labels in use stay visible on the card with the
  re-accept path — no manufactured proposals).
- **The relation write gate**: `knowledge_connect` accepts only accepted
  keys, names or aliases — a typed refusal carries the accepted list; an
  `ent_…` id that does not resolve is a dangling-reference error (never a
  new entity named by an id); a name miss still creates the endpoint
  (compatibility); endpoints, edge and contribution commit in ONE
  transaction (a later failure orphans nothing) and the event reports the
  committed ids; the `confidence` argument is ignored (host policy). The
  distiller's undeclared verb joins the ONE kinded correction (both label
  sets), then a named failure; both drivers recheck every verb against the
  live registry after the batch's own promotions, inside the transaction.
- **Declared-only endpoints, for real**: a two-pass, ambiguity-safe
  declaration resolver — pass 1 resolves every declared entity (existing
  by name/alias/id, new through the batch overlay) into a batch-local
  index and refuses the batch on a collision; pass 2 resolves relationship
  endpoints against that index ONLY (the store-wide bypass goes; omitted
  ids subtracted under every spelling), with regression tests.
- **Evidence and contributions** (schema **v6**): the extraction's edges
  cite `evidence_observations` — ORIGINAL zero-based slots that survive
  the parser's cap and compaction — and a `basis` (`stated | implied |
  inferred`); a slot is support only when its observation was created,
  merged or an identical duplicate in this batch; a new
  `RelationshipContribution` ledger — one distilled unit per edge per
  session (same-batch citations fold into it with the strongest basis),
  one agent unit per edge per execution (none without one); the identity
  is checked BEFORE convergence, so retries and re-executions never
  inflate confidence. `inferred` edges are candidates, not facts. Legacy
  edges keep their fields and gain NO fabricated evidence ("evidence not
  recorded"; `type_status: unregistered` for a label the registry never
  took).
- **Corroboration, not probability**: the edge's numeric `confidence`
  stays (compatibility) and is documented as a corroboration heuristic —
  the initial value by basis, converged at most once per unit; the edge
  exposes `support` (distinct non-empty sessions), the `basis` mix (with
  `unrecorded` for a legacy edge), first/last support and `type_status`.
  Symmetry is deferred (a legacy reverse edge beside a new symmetric one
  is a migration question of its own).
- **Contract 0.6.0**: `GET /api/knowledge/relationships/{id}` — the edge
  with its definition and registry status, basis mix, support count,
  first/last support, and its contributions (bounded, newest first,
  `truncated`; each with provenance, the supporting records hydrated with
  their status, the requested type, the asserted endpoints); the dossier's
  edges carry the summary through ONE batched query; the route joins the
  browse prefixes (no-store on every response).
- **The Memory view**: relationship chips on the Graph pane's neighbour
  rows (`aria-pressed`, keyboard-reachable) open the **inspector**: the
  verb's definition and registry status (a retired verb in use: "cannot
  assign" + a link to the registry card through an app callback), the
  basis mix, the distinct support count, first/last support, the
  contributions with their records (cards) and session links (when
  resolvable); legacy edges read "evidence not recorded"; announcements go
  through a short persistent status element; stale detail requests are
  cancelled.
- **Harness, frozen BEFORE the prompts change**:
  `distiller/testdata/relation-governance.json` — hand-adjudicated
  extractions with the EXPECTED committed edges and evidence record ids:
  positive controls and malformed affirmative inputs (a co-mention cited
  as evidence, a hole before a valid observation, index 20, a superseded
  citation, a retired verb, a pending verb with and without its proposal,
  a dangling id, a self-loop, a colliding new alias, an omitted entity by
  id), promotion (third distinct session, same-session retry, mismatched
  definition, entity/relation same key, shared caps), and the adversarial
  semantics set (negation, quotation, hypothetical, a plan, a correction)
  whose expected edges are often empty. The gate separates STRUCTURAL
  rejections the host proves (counts and ids equal) from SEMANTIC judgments
  the fixtures adjudicate; the transactional cases (rollback across edge +
  contribution + marker, the ledger replay BELOW the terminal marker, the
  migration) run under `ALAYA_DRIVER=ladybug` in the real-driver task —
  never in the budget. No live model in tests.
- **Migration v5 → v6** on a COPY of the operator's graph first (the
  relationship fields and ids identical; contributions empty); the newer-
  schema refusal and the surviving-marker rule hold.
- **Docs**: product-context, the memory-graph record, cli.md, the alaya /
  distiller / frontend AGENTS.

## Why this shape, and what it defers

The smallest principled design (research §"Smallest principled design"):
vocabulary governance reuses the entity-type machinery; evidence is a
contribution ledger beside the edge (not reified facts, not opaque
arrays); confidence stays numeric for compatibility but is exposed as
corroboration. **Deferred**: symmetric verbs (a legacy reverse edge
beside a new symmetric one is a migration question of its own), inverse mappings
(`works_on` ↔ `assigned_to` need participant roles), temporal validity,
arbitrary edge properties, inference/transitivity, a path tool, multi-hop
recall expansion (benchmarked first), agent strict endpoint creation (a
contract change of its own), a `Mentions` write (traversal indexing, not
evidence).

## Out of scope (recorded)

Deleting or editing edges from the UI (read-only stays); automatic
retirement or rewrite of legacy labels; relation domain/range enforcement
(a warning at most, later); the ontology rename (still slice 3's
leftover — folded here only if trivial).
