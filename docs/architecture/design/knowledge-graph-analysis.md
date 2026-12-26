---
id: docs.architecture.design.knowledge-graph-analysis
title: Knowledge graph: why it is not ticking
type: design
area: architecture
status: active
summary: A code-first analysis of why the knowledge graph was starving: the evidence, the findings by severity, and the fixes in order.
tags: [knowledge-graph, memory, distiller, recall]
updated: 2026-12-23
---
# Knowledge graph: why it is not ticking

A code-first analysis of the memory layer's knowledge domain
(`shards/memory`). Its evidence was a read-only copy of the operator's
database at the time; **no figure, count or record text from that copy is
kept here** — the findings are stated structurally, with the code
references, so the document can live in the repository. Analysis only —
no code was changed. Line references are to `shards/memory/` at `d35eaeb`.

## The one-paragraph verdict

The graph is starving, and what does reach it is mis-shaped. **About half
the distilled sessions were dead-lettered — permanently excluded from the
graph — and among the recent, substantive research sessions nearly every
one had failed.** The proximate cause is a strict JSON decode that lets one
mistyped field kill a whole session, retried identically three times and
then abandoned with no record of why and no way back. Beneath that, the
entity layer splits identities it should merge, locks type errors in
forever, has never promoted a single learned type while retiring verbs
that were in use, and the recall lane called "graph" never traverses an
edge.

## What the evidence showed (qualitatively)

| Measure | Reading |
|---|---|
| Distillation markers | most marked ok, a large minority dead-lettered, a few retrying |
| Recent sessions | the dead letters concentrate in the substantive research sessions |
| Memory rows | the great majority are superseded `resource_skill` tombstones; a small minority are distilled experiential records |
| Entities | a quarter untyped (`other`); most of the rest tools, concepts, organizations |
| Entity confidence | never updated after creation |
| `ontology_type` vs `type` | identical on every row — the v5 "precise" column has never carried extra information |
| Relates edges | a third use the generic fallback `related_to`; many have no ledger row; a fifth of the entities are isolated |
| Mentions edges | the table is never written |
| Ontology proposals ever | a handful, each with exactly one vote; none promoted; the legacy verbs were retired while edges still used them |

## Findings, by severity

### P0 — The graph is starving: the dead-letter rate is about half, and rising

**F1. One mistyped field kills the whole session.** `distiller/extract.go:84`
decodes the model's JSON with one strict `json.Unmarshal` into a struct whose
`Observation.Content` is a `string`. The configured distillation model
emits `content` as an *object* in some slot on every attempt — a different
slot each time. The decode fails before the lenient per-item path that
follows it (`slotMap`, line 96) ever runs. That path was built precisely to
drop individual invalid observations and remap evidence slots; the strict
top-level decode defeats it.

**F2. Deterministic failures are retried identically.** `distiller.go:262`
dead-letters at the third attempt. Each retry sends the *same* prompt — up
to 200 messages / ~250 K chars — with no JSON format requested
(`daemon/boot/serve.go:30` passes `nil` options). When the failure is a
model habit rather than a transport blip, three identical attempts are three
guaranteed failures and a large bill. The log shows exactly this: the
session fails on one slot, then another, then is dead.

**F3. Dead-letter is terminal with no way back.** Nothing in `daemon/`,
`boot/`, or `contracts/openapi.yaml` mentions dead letters. A session's
knowledge is lost from the graph permanently; the only remedy is to edit
`AlayaMeta` by hand.

**F4. The marker records no reason.** `zh/domain/memory.go:182` —
`DistillationMarker{Attempts, DeadLetter, At}`. The *why* exists only in the
passing log line. After a restart the operator sees "dead" and nothing else.

**Contributing:** `prompt.go:32-37` never states the parser's 20-observation
cap (`extract.go:96`), so overflow is silently dropped; long research
transcripts push the model toward more observations and so more chances to
malform one.

### P1 — Entity identity splits instead of merging

**F5. The alias union on bump never checks for an existing entity with that
name.** `alaya/internal/ladybug/apply_store.go:133`. When a later batch
upserts "Acme Corporation" with aliases `[Acme, ACME]`, the aliases are
appended without looking for rows already named `acme` / `acme-corp`. The
lookup order (`id → normalized_name → aliases`, lines 106–112) then
guarantees the split is permanent: a later "Acme" resolves to the standalone
row before the alias is ever consulted. **Data shape: the short name and
the abbreviation exist as entity rows *and* as aliases of the full name —
three nodes for one company, edges divided between them.** The same happens
when one session titles something "X — reactions and files" and another
"X & Reactions".

### P1 — Type errors are permanent; the ontology never learns

**F6. `refine` only narrows to a descendant** (`alaya/ontology.go:252`,
called at `apply.go:258`). All seven seed entity types are sibling roots, so
`other → place` can never happen through distillation. **Data shape:**
countries and companies filed under `other` (the definition of `place`:
"a city, a country, a building"). Once wrong, wrong forever. The
definitions are fine; this is model behavior the layer cannot correct.

**F7. Promotion is practically unreachable.** A type promotes on the third
proposal with name + parent + definition **verbatim** from distinct sessions
(`ontology_proposals.go:194`). LLMs do not reproduce definitions verbatim.
A handful of proposals ever, one vote each, zero promoted. Meanwhile the
knowledge-ontology migration **retired seven legacy verbs**
(`competes_with`, `operates_in`, `reports_on`, `sensitive_to`,
`pegged_against`, `ticker_of`, `intervenes_in`) — "frequency is not
approval" — while existing edges still carried them. They are now refused at
the service boundary, so the model falls back to `related_to` (the largest
single share of edges).
**Net effect: the graph's vocabulary shrank.**

### P2 — The "graph lane" does not use the graph

**F8.** `alaya/recall.go:33-50`: the lane splits the query into single
tokens, exact-matches each token against an entity's *full* normalized name
or alias, then fetches records whose `entities` array names it. A multi-word
entity — a company, a sports team, a named place — can never match a single
token; nearly every entity in the graph is multi-word and therefore
invisible to recall. **Zero `Relates` edges are traversed.** Per token:
three Entity scans plus one full Memory scan.

**F9. `Mentions` is dead.** `db.go:523` creates it; nothing writes it.
The comment at `memory_store.go:584` says it "is maintained". The
Memory↔Entity link is the `entities STRING[]` property with no index, so
`RecordsMentioning` is a full table scan — most of it tombstones.

**F10. Memory table bloat.** The boot-time resource index rewrites through
`Revise{Supersedes}` and never prunes: thousands of superseded
`resource_skill` rows for a dozen live ones. Every FTS, vector and mention
scan pays for them. Those rows also carry `source=distiller` and are stamped
with the `user` entity — misleading provenance for an index, not a
distillation.

### P3 — Dead fields and small gaps

- **F11.** `Entity.confidence` is set once (0.5) and never touched on bump;
  `mention_count` counts *batches that named it*, not mentions (the `user`
  entity's stored count was orders of magnitude below the rows referencing
  it). Both mislead.
- **F12.** v6 added the relationship ledger with no backfill: the edges
  that predate it have no evidence row and never will.
- **F13.** `FinishedSessions(ctx, 50)` (`distiller.go:163`,
  `boot/distillsource.go`) is the 50 most-recent sessions by update time;
  marked ones are skipped in `Pass`. Sessions created faster than the
  10-minute idle + 5-minute tick fall out of the window unprocessed. Not
  biting at the time of the analysis, but the marker history showed research
  sessions created about a minute and a half apart.
- **F14.** Orphan markers: a cleared conversation store leaves alaya's
  markers behind. Harmless; never GC'd.

## The relationship gate — where good edges die and bad ones pass

Every relationship the model emits walks eight doors in `apply.go:294-350`;
it is written only if it passes all of them. Read against the graph:

| Door | Rule | Effect |
|---|---|---|
| 1–3 | endpoints not omitted; verb is snake_case | fine |
| **4** | **both endpoints must be declared in THIS extraction's `entities` array** — the index is batch-local, never the store (`declarationIndex`, D-R3) | cross-session linking depends on the model re-listing every entity by exact name every time → a fifth of the entities isolated; the single largest connectivity loss |
| 5 | from ≠ to | fine (the self-loops predate it) |
| **6** | **`inferred` is not written at all** — a note, then `continue` | the prompt promises "recorded as a candidate"; the backend discards it. Every inference is lost |
| 7 | basis must be stated or implied | fine |
| **8** | **evidence = the model's 0-based slot numbers** through `slotMap` → `evidenceRecords`; no usable slot → dropped | LLMs misindex their own output constantly (and lenient decode turns more slots into −1). A misnumbered citation kills a true edge; a wrong-but-valid slot passes — **the gate checks slot validity, never relevance** |

Beneath the gate: **ten accepted verbs, seven retired** — `related_to`
dominates because the specific verbs are refused by name; **no relation
signature** — `member_of: "X is a member of the group Y"` is prose only, so
a flipped edge is accepted at 0.9 if its slot is valid; **confidence frozen
by basis** (0.9 / 0.7, converged once per unit) — the edges at 0.5 are the
legacy ones with no ledger, and they can never move; **the gate's decisions
are not counted** — the report lines reach the worker log and are gone after
a restart, so nobody can see which door the graph's connectivity dies at.

## Recommended fixes, in order

1. **Decode observations leniently** (`extract.go`): decode
   `observations` as `[]json.RawMessage`, unmarshal each item on its own,
   and route a failed item into the existing `slotMap = -1` path (or coerce
   an object-valued `content` via a `{"text"|"summary"|"content"}` key
   lookup). The slot-remap machinery already exists; this is the change it
   was built for. Also decode `tags`/`entities`/`confidence` per item.
2. **Stop retrying identical prompts** (`distiller.go`): request JSON
   output format through the provider options on every call; on a parse
   failure, retry *once* with a correction instruction that quotes the
   offending path; cap retries at 2 for parse-class errors.
3. **Record the reason** in `DistillationMarker` (`zh/domain` + the
   marker codec in `db.go:672` / `ontology_write.go:190`) and surface it.
4. **Add a re-queue path** — a `POST /api/memory/distillation/{session}/retry`
   (contract-first) that clears the dead-letter marker; the next pass
   picks it up. Then re-queue the dead-lettered sessions.
5. **Fix the alias collision** (`apply_store.go:133`): before unioning an
   alias, look up an entity whose `normalized_name` equals it; if one
   exists and differs from the target, merge (re-point edges, fold
   `mention_count`) or refuse the alias with a reported line — never both
   rows.
6. **Let a confident sibling re-type** — or at least let the *agent* path
   (`knowledge_connect`) do what the distiller path may not. Today the
   operator has no correction surface for a mistyped entity.
7. **Reconsider verbatim promotion** (3 identical definitions): match on
   normalized name + parent, with definition similarity above a floor; and
   re-accept the retired verbs that are in use rather than refusing them.
8. **Make the graph lane a graph lane**: n-gram entity matching against
   names and aliases (the `Mentions` table, once written, makes the
   record lookup an index walk), then one hop over `Relates` to pull
   records mentioning neighbours.
9. **Prune superseded resource-index rows** at rewrite time (or keep the
   index out of the `Memory` table entirely — it is a derived cache, and
   the constitution already treats it as one under `data/indexes/`).

## What this analysis did not do

No code changed. The probes were throwaway programs under `/tmp` run
against a copy; the operator's database was never opened for write.
