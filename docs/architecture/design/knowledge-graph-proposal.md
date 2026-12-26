---
id: docs.architecture.design.knowledge-graph-proposal
title: Proposal — Alaya v2: a memory that is fed, scoped, trusted, shaped and shown
type: design
area: architecture
status: active
summary: The seven-part proposal for the memory layer and its knowledge graph, with what is built and what remains.
tags: [knowledge-graph, memory, dream, distiller, recall]
updated: 2026-12-23
---
# Proposal — Alaya v2: a memory that is fed, scoped, trusted, shaped and shown

Status: **the backend is complete** — A1–A6, R1–R4, B1 v1, B2–B10, Q1–Q2, C1–C2, X1–X4, each a commit on `analysis/knowledge-graph`; remaining: D (the map), F (the dream cycle), G (the health card UI). Supersedes
the first proposal. Built on the [evidence](knowledge-graph-analysis.md)
and the [critic's review](knowledge-graph-critique.md). Line references
are to `main` 72cd181. Sizes: S ≤ ½ day, M ≤ 2 days, L ≤ 4 days.

## The bet

The analysis found bugs; the critique found the assumptions under them.
Alaya today assumes statements repeat verbatim (they do not — every record
has exactly one contribution), that everything is about the user (it is
not — eighty free-text subjects and four wards' research share one pool),
that operators never forget (they cannot — nothing deletes), and that a
graph is something you store rather than ask (one query shape, zero edges
traversed by recall). **v2 fixes the assumptions, then the bugs, then the
view.** Realms before dreams; evidence before the inspector shows it.

Goals:

1. No session lost to a model habit; every failure explained and reversible.
2. A record belongs to a realm; an agent reads only its realms; deleting a ward deletes its memory; the operator can forget anything.
3. A statement restated in other words is one statement with two sources. A correction names what it corrects. A record says when it was true.
4. One real-world thing is one node, typed as well as the evidence allows; the ontology learns the types the data asks for.
5. Recall follows the graph; the graph can be asked a graph question.
6. The whole graph on one screen with graphify-grade detail, honest about what it shows, ticking when a distillation commits.

Non-goals: a new storage engine; multi-user; graph algorithms beyond
bounded paths; editing the graph by hand beyond the operator actions named
here; moving the resource index out of `Memory` (a constitution decision).

## Sequencing

```
A1–A3 distiller ─► R1 realms ─► R3 cascade ─► R4 forget ─► X1/X2 evidence ─► A4/A5 re-queue, window
                         │                                               │
                         ▼                                               ▼
                   D1 endpoint ─► D2–D8 the map                   B identity · types · signatures · vocabulary
                                                                         │
                                                                         ▼
                                              Q query surface ─► C recall follows the graph ─► X3/X4/X5 ─► F dream
                                                                         G health throughout
```

Realms come before the map so the map can colour by realm and before the
dream so it cannot generalize across wards. Each slice ships alone.

---

## Part A — Stop the bleeding (the distiller)

### A1 · Decode leniently, item by item — S ✅ slice 1
`distiller/extract.go`

- `observations`, `entities`, `relationships`, `proposed_types` decode as
  `[]json.RawMessage`; each item decodes alone. Coercions: `content` object
  → the longest string among `text | content | summary | value | body |
  statement | note | description`; array → joined with `\n`; number →
  formatted. `tags` / `aliases` string → `[s]`; array → the strings only.
  `confidence` string → parsed. `entities` array of `{name}` → the names.
  An item still unusable is dropped into the existing `slotMap = −1` path.
- An array that is a single object reads as one item; one keyed by
  numerals reads in key order. `observations` not an array at all is the
  one whole-document failure left (A2 answers it).
- Every coercion and drop is a note the worker logs, in the model's terms:
  `observation 17: content was an object; took "text"`.
- The output contract states the caps (20 / 20 / 20) the parser enforces.

### A2 · Retry smart — S ✅ slice 1
`distiller/distiller.go`, `daemon/boot/serve.go`

- JSON mode on every extraction call when the caller can ask for it (an
  optional `CompleteJSON` the daemon adapter implements as
  `response_format: {type: json_object}` on the OpenAI-compatible path
  every provider uses here; a `4xx` rejection retries once without it).
- A parse failure gets ONE corrective completion that quotes the path
  (`observations: invalid character…`), the same shape as the undeclared-
  type correction. The second failure counts the attempt as today.
- Dead-letter stays at 3 — now reachable only by transport failures.

### A3 · Record why — S ✅ slice 1
`zh/domain/memory.go`, `alaya/store.go`, `markers.go`, the two drivers

- `DistillationMarker` gains `Reason` (≤ 512 chars) and `ErrorCode`
  (omitempty — old markers decode). A new seam method
  `MarkDistillationFailure(ctx, session, attempts, dead, reason, code)`
  carries it; the success marker inside the transaction is unchanged.

### A4 · Re-queue — M — contract-first
`contracts/openapi.yaml` → `task codegen` → `daemon/server` → `distiller`

- `GET /api/memory/distillation/status` → `{ ok, dead, retry, dead_sessions:
  [{session_id, attempts, at, reason, error_code, session_gone}],
  last_pass? }` — loopback, `no-store`.
- `POST /api/memory/distillation/retry { sessions?: [id], all?: bool }` →
  clears the dead-letter marker and **kicks** the worker (`Kick()`, at most
  once a minute). Emits `alaya_tool_invoked { tool: distillation_retry }`.
- Recoverable: a dead session whose transcript still exists. One whose
  transcript was cleared is an orphan, and the response says so.

### A5 · The window — S
`daemon/boot/distillsource.go`

- Ask the source for unmarked finished sessions first so a burst cannot push
  an unprocessed session past the 50 most recent.

### A6 · Trace to the message — M ✅ implemented
`distiller/extract.go`, `alaya/apply.go`, `Contribution`

- The transcript is rendered with message indices (`[12] USER: …`); an
  observation may carry `message: 12` (or `evidence_quote`, located by
  normalized substring); the contribution gets that `MessageSeq` and the
  record's provenance points at the message. The inspector links to the
  Timeline. Today all 398 contributions have `message_seq = nil`.

---

## Part R — Realms and boundaries

### R1 · A realm on every record and edge — L — schema v7 ✅ implemented
`zh/domain`, `alaya`, `ladybug`, `distiller`, `daemon/boot`

- **A realm is a namespace of memory**: `user` (the operator's own model —
  written by chat sessions and by agents allowed to), `ward:<id>` (a ward's
  working knowledge), `shared` (common knowledge the operator promotes),
  `legacy` (the backfill's orphaned records — out of every default scope,
  reviewable, forgettable as a whole).
- **Records and edges carry `realm`** (v7 `ALTER ADD`); contributions carry
  it through provenance. **Entities are global vocabulary with visibility**:
  `Entity.realm` (first assertion) and `Entity.visible_in STRING[]` (every
  realm that asserted it by exact name or alias); an operator flag
  `visibility: private` confines one to its realm. A write in realm R that
  names an existing shared entity adds R to `visible_in`; a private entity
  is never matched from outside its realm.
- **`subject` becomes closed**: `user | agent | environment`; the free text
  the model wrote moves to `tags` as `topic:<text>`.
- **Who writes where**: the distiller writes to `ward:<id>` when the
  session has a ward, else `user`; `AlayaHostContext` carries the realm;
  the agent path derives it from the run's ward. Research agents default to
  writing into their ward only (`AgentSpec.MemoryPolicy.WritesUserModel`,
  default false) — the user model stops absorbing solar policy.
- **Backfill at boot** (the composition root, which alone may read both
  stores — alaya never reads zbot.db): every record and edge with a
  `session_id` gets the session's realm; sessions gone → `legacy`.
  One bounded pass, idempotent, logged with its counts.

### R2 · Scoped recall and per-agent extraction policy — M ✅ (scopes; the extraction policy rides the realm — a ward session's output lands in its ward by construction; `WritesUserModel` deferred)
`alaya/recall.go`, `zh/domain`, `engines/einohand/lib/registry`, `run_prepare.go`

- `RecallRequest.Scopes []string` — the realms the caller may read. A ward
  run passes `{user, ward:<id>, shared}`; Quick Chat `{user, shared}`; the
  operator's browse passes `operator` (all). An empty scope is a refusal,
  never "everything". Every lane (keyword, vector, graph) filters by realm
  before fusion; `About` and `RecordsMentioning` honour the same scopes.
- `AgentSpec.MemoryPolicy { Extract bool (default true for ward agents),
  Kinds []MemoryKind, MaxObservations int, WritesUserModel bool }` reaches
  the distiller through `Session` and the prompt ("extract procedures and
  observations about this ward's work; do not record the user").

### R3 · Deleting a ward deletes its memory — S ✅ implemented
`daemon/warddelete`, `alaya`

- After the sessions go: `ForgetRealm(ctx, "ward:<id>")` in one
  transaction — records, contributions, edges, edge ledger rows, `Mentions`;
  entities lose the realm from `visible_in` and are deleted when none is
  left. One `alaya_tool_invoked { tool: forget_realm }`. The constitution's
  sentence becomes "Deletion removes the ward, its sessions and its memory
  realm."

### R4 · The operator forgets — M — contract-first ✅ implemented

| Route | Effect |
|---|---|
| `DELETE /api/memory/records/{id}` | the record, its contributions, its id from every edge's `record_ids`; an edge left with no evidence is flagged `unsupported` (kept, visible) |
| `DELETE /api/knowledge/entities/{id}` | the entity, its edges and their ledger rows, its id from every `Memory.entities`, its `Mentions` |
| `DELETE /api/knowledge/relationships/{id}` | the edge and its ledger rows |
| `DELETE /api/memory/realms/{id}` | R3's operation for any realm (the `legacy` realm's "Forget all") |

Hard delete, because a tombstone retains the content. Loopback; the UI's
standard danger confirmation; one `alaya_tool_invoked { tool: forget,
affected_ids }` carries ids, never content — the Timeline keeps the fact
that something was forgotten, not the thing. Agents never call these.

---

## Part X — An evidence model that fires

### X1 · Semantic dedup at write — M ✅ implemented
`alaya/memory.go` (`prepareObservationWith`), the embedding producer

- After the exact match fails: active records of the same realm and kind,
  nearest by cosine. **≥ 0.95** → the same statement: converge confidence,
  add the contribution, union entities, keep the older content (or the
  longer when the new one is ≥ 1.5× — a restatement with more). **0.80 –
  0.95** → a `near_duplicate` link (new record, `related: [older id]`),
  surfaced in the inspector as "Possibly the same as…" with *Merge*.
  Below → a new record. A correction supersedes its nearest record
  ≥ **0.86**.
- **Calibrated** against the real model over a real store's vectors
  (`calibration_probe_test.go` — the pairs are the owner's and are never
  committed; only the scores are kept here). The first numbers
  (0.92 / 0.80) were guesses, and the measurement
  moved two of the three: distinct facts about one subject reach 0.898
  while a true paraphrase sits at 0.886 — inseparable, so only the
  near-verbatim (≥ 0.996) merges and the bar rose to 0.95; a correction's
  wrong target scored 0.813 against a right one at 0.885, so the target
  bar rose to 0.86. A day later the third number: a promotion vote's
  rewording of a definition lands at 0.844–0.998 and a different meaning
  comes closest at 0.817 — a band 0.027 wide — and the guess, 0.85, sat
  ABOVE the lowest rewording, refusing a real one as a conflict. It is
  0.83, the midpoint. The flag's floor stays at 0.80, where genuine
  restatements begin. And the dream's briefings left the lane entirely:
  they quote whole lines, so two entities' briefings scored 0.95–0.99
  and a briefing echoed its own correction at 0.84 — every one a wrong
  merge or supersession waiting on a warm burst. The dream's idempotency
  is by evidence set instead of by text (`briefingsFor`), and the duplicates
  it had already written fold on the next dream (`dream_consolidate`).
- The candidate's vector is computed synchronously (one `EmbedQuery`,
  milliseconds). A cold embedder skips X1 and logs it — degrades to today.
- The confidence shown anywhere is read as corroboration: "2 sources,
  stated" — never a probability.

### X2 · A correction names its target — M ✅ implemented
`alaya/memory.go`, `distiller/prompt.go`

- A `correction` observation carries `corrects` (the record's content or a
  quote from it). The service resolves it like X1 (≥ 0.80 across the
  realm's active records of any kind) and supersedes the target through
  the `Revise` path — the chain `memory_revise` already builds. Unresolved →
  recorded with `supersedes` empty and flagged `untargeted`; the health
  card counts it. Today all four corrections are untargeted and invisible.

### X3 · Valid-time — S — schema v8 ✅ implemented
- `Memory.valid_from`, `Memory.valid_to` (nullable). The distiller's
  observation may carry `valid_from` (a year, a month, a date). When X1/X2
  supersedes a record, the old one gets `valid_to = now`. Recall excludes
  `valid_to < now` unless `IncludeSuperseded`; the inspector shows
  "true from … to …". "Switched from X to Y" becomes: X, true until today.

### X4 · Agent assertions need evidence — S ✅ implemented
`alaya/kg.go`, `tools.go`

- `knowledge_connect` gains `evidence_record_ids`; with ≥ 1 cited record the
  edge is `stated` at 0.9; without, it stays `agent_assertion` at 0.6 and
  the inspector says "agent's assertion, no evidence".

---

## Part B — Shape the graph

### B1 · Alias collisions: refuse, report, then merge — M ✅ v1 (strip + report) · ✅ v3 (the merge endpoint)
`alaya/internal/ladybug/apply_store.go:133`; contract + handler (v2)

- **v3, the merge endpoint (2026-12-21):**
  `GET /api/knowledge/entities/{id}/duplicates` — every other row that
  answers to the entity's name or aliases, with the shared spellings;
  `POST /api/knowledge/entities/{id}/merge {into}` — one transaction:
  records, edges with their evidence, counts and the free aliases move, an
  edge between the two is dropped, the folded row is deleted, one
  `entity_merge` event. A merge moves evidence and adds none (the higher
  confidence stands, nothing converges). `knowledge.merge` proves it over
  the real daemon.
- **v2 correction, from the first live re-queue (2026-12-20):** the critique's
  extra rule — a declared NAME that is another row's alias refuses the
  batch (D-R3, G1b #3) — was a dead-letter loop on real data. The model
  named a model variant (a stored alias of the base name) the only way it
  could, on every retry; most of the re-queued sessions died on it, the
  rest on an abbreviation being both a row and the full name's alias. A name
  that is ONE row's alias now RESOLVES to that row and is reported; a stale
  alias of another row is a merge-candidate note; only a name TWO rows
  claim as an alias still refuses. The v1 alias-LIST rule is unchanged.

- v1: before an alias is unioned, an entity whose `normalized_name` equals
  it refuses the alias with a report line. v2:
  `GET /api/knowledge/entities/{id}/duplicates`,
  `POST /api/knowledge/entities/{id}/merge { into }` — one transaction
  re-points edges and `Memory.entities`, folds counts, deletes the folded
  row; emits `entity_merge`. The case in store: a short name, its
  abbreviation and the full name, as three rows.

### B2 · A correction surface for types — M ✅ (the retype route; the 3-session suggestion deferred)
- `PATCH /api/knowledge/entities/{id} { ontology_type }` — operator-only,
  typed refusals, emits `entity_retype`. The distiller stays narrow. A
  **suggestion** (never a write) when ≥ 3 distinct sessions assign a
  sibling type: `type_suggestion { key, support }` on the dossier.

### B3 · Promotion that can happen; verbs that return — S ✅ (similarity; the verbs return by operator decision through the existing route)
- A vote matches on normalized `name` + `parent` + **definition similarity**
  (cosine ≥ 0.85 over embedded definitions — the producer does it) instead
  of verbatim; still 3 distinct sessions; the card shows "2 / 3".
- The seven retired verbs return through the existing decision endpoint
  after operator review; the edge inspector offers "Retired — re-accept?".

### B4 · Honest counts — S ✅ (mention_count; confidence on entities left as is, documented)
- `mention_count` counts the observation mentions in the batch (not one
  per upsert); `confidence` converges with the records that mention it or
  leaves the API. A v7 step recomputes both from active records.

### B5 · A backbone the data asked for — M ✅ (the seeds; the retired verbs return by operator decision)
`ladybug/ontology_store.go` (seeds), `prompt.go`

- Entity seeds gain `document` (a file, a judgment, a statute, a paper),
  `event` (a dated occurrence) and `claim` (an assertion with a holder).
  The four types the system proposed and the rule blocked —
  `court_judgment`, `statute`, `ward`, `generated_image` — become
  `document`, `document`, `project` (or a `workspace` under it), `document`.
  Relation seeds gain `cites`, `ruled_on`, `enacted`, `asserts`,
  `occurred_on`, `participant_in`, plus `founded`, `employs`,
  `subsidiary_of`, `collaborates_with`, `derives_from`, `caused_by`,
  `targets`, `produced`, `participated_in`. Verbs get a hierarchy
  (`competes_with ⊂ related_to`) so a refusal can offer the parent.

### B6 · Relation signatures — M ✅ (report + implied basis; the tighten-to-refuse step waits for the live retypes)
`domain.OntologyType` gains `from_types`, `to_types` for relation kinds;
validated at the gate (`member_of: person|organization → organization`,
`works_on: person → project`, `located_in: place|organization → place`…).
Ship as report + write at *implied* confidence; tighten to refuse once B2
has corrected the live mistypings.

### B7 · Few-shot in the contract — S ✅ implemented
One stated edge with its evidence, one implied, one inferred, one
*rejected* (a record that mentions both endpoints without asserting the
predicate). And the rule the ontology states: `related_to` is a choice,
never a fallback.

### B8 · Endpoints resolve against the store — M ✅ implemented
`alaya/apply.go:306`, `declarationIndex`

- Door 4 today: an endpoint must be declared in *this* extraction. Keep
  the omitted-entity gate for new entities; bind an endpoint that resolves
  by exact normalized name **or alias** to an existing, accepted, non-omitted
  entity; report `endpoint existing`.

### B9 · Evidence by content, not index — M ✅ implemented
`apply_relationships.go` (`evidenceRecords`), `extract.go`

- Accept `evidence_quote` beside the slot. A cited observation naming
  neither endpoint is not evidence — drop the citation. Fallback when no
  citation is usable: the observations mentioning **both** endpoints; one
  → bind it, basis downgraded to `implied`, noted.

### B10 · Inferred edges are candidates — S ✅ implemented
Written with `basis: inferred`, 0.5, flagged `candidate`, excluded from
recall and the main `About` list; a later stated/implied contribution
promotes them. Today they are discarded (`apply.go:318`).

---

## Part Q — Make it a graph

### Q1 · Bounded paths and patterns — M — contract-first ✅ (paths; patterns deferred)
- `POST /api/knowledge/graph/query { from, to, max_hops ≤ 4 }` → the paths,
  bounded, as `Subgraph` per path; `GET …/entities/{id}/context?depth=`
  already exists. A bounded BFS in Go over the neighbour reads at this
  scale (hundreds of nodes today, low thousands ahead); the ALGO extension is
  deferred until a query needs it.
- The recall lane's one hop (C1) uses the same primitive.

### Q2 · Write `Mentions` — S — schema v7 backfill ✅ implemented
The distiller's transaction and the agent path create
`(:Memory)-[:Mentions]->(:Entity)` beside the array; a v7 step backfills
from `Memory.entities` (4898 references, none dangling). The comment at
`memory_store.go:584` that says it "is maintained" becomes true.

---

## Part C — Recall follows the graph

### C1 · A graph lane — M ✅ implemented
`alaya/recall.go:33`

- An in-memory name/alias index on `System` (rebuilt on entity and ontology
  writes, bounded); the query's 1–3-grams resolve "acme corporation",
  "acme corp". `RecordsMentioning` through `Mentions`. A fourth lane,
  **graph-1hop**: records mentioning the *neighbours* of a matched entity,
  fused by RRF at `alaya.recall.graph_weight` (default 0.5 of the entity
  lane). The golden harness must hold its floors and gain on entity-bearing
  queries; a multi-word golden set is added.

### C2 · Stop paying for tombstones — S ✅ implemented
Superseded `resource_*` rows are deleted at the rewrite that supersedes
them (every read already excludes them); index rows take `source=index`.

---

## Part D — The map

### D1 · One endpoint for the whole graph — M — contract-first
`GET /api/knowledge/graph?q=&types=&ontology_type=&basis=&realm=&include_isolated=&limit=&cursor=`
→ `{ items: [GraphNode], relationships: [Relationship], stats: GraphStats,
next_cursor? }`, loopback, `no-store`. `GraphNode` = `Entity` + `realm`,
`degree_in`, `degree_out`, `records`. `GraphStats` over the full graph
regardless of page: `{ entities, relationships, isolated, by_type, by_realm,
by_basis, proposals_pending, retired_verbs_in_use, dead_lettered_sessions }`.
Nodes ranked by degree then mentions over the 5,000 cap. Ego views reuse
the dossier endpoint.

### D2 · Layout and renderer — a decision

| Option | Size | Render | Why / why not |
|---|---|---|---|
| **d3-force + d3-zoom, SVG in Svelte 5** ✅ | ~45 KB | SVG | Nodes are DOM: themeable with `--ds-*` tokens, focusable, named to screen readers. Fine to ~1,500 visible nodes. The team already renders the graph in SVG. |
| sigma v3 + graphology | ~215 KB | WebGL | Prettiest per line, smooth at 100 k nodes — a canvas to screen readers, blind to CSS tokens. |
| vis-network (graphify's export) | ~1,000 KB | Canvas | Heavy; dated defaults. |

Chosen on accessibility, theming and the node ceiling — not size. Lazy
chunk via the `{#await import(…)}` pattern `App.svelte` uses. Past ~1,500
visible nodes the renderer swaps to sigma behind the same layout store; if
the operator prefers sigma's look from the start, it is sound on the same
store.

### D3 · Visual language
All colour and motion through tokens; both themes; nothing hardcoded.

- **Canvas.** `--ds-color-work-background`; a dot grid (24 px, the subtle
  border token at 40%) in an SVG `<pattern>` that pans and scales with the
  graph, fading above 2×.
- **Colour by realm or by type** (a toggle): realm is the outer ring of
  every node (`user` accent, ward hues, `shared` neutral, `legacy` muted);
  type is the fill — `--ds-graph-type-*`, a categorical ramp in the
  composer ray's register; a proposed type takes its parent's hue at 60%
  saturation; `other` neutral. The legend shows counts; clicking a swatch
  filters.
- **Nodes.** `r = 5 + 2.4·ln(1 + degree)`; a 2 px surface stroke; glow only
  on hover, selection and just-arrived; isolated nodes smaller and dimmer,
  toggleable; `candidate` edges and `untargeted` records as hollow markers.
- **Labels.** `--ds-font-sans` 11–12 px, `paint-order: stroke` halo; always
  for degree ≥ 3, selected, hovered; otherwise from 1.4×. Truncated at 28.
- **Edges.** Quadratic curves (0.18), a gradient per *type pair*, opacity
  `0.35 + 0.5·confidence`. **The audit trail is the dash pattern:** solid
  *stated*, `6 3` *implied*, `2 3` *inferred* (candidates), `--ds-color-muted`
  for `unrecorded` (legacy), `10 4 2 4` in the warning colour for a retired
  verb with a ⚠ at the midpoint. Arrowheads scale with zoom.
- **Hover.** Tooltip: *name · type · N relationships · M mentions · last
  mentioned*. Everything a hop away dims to 18% over 160 ms; a focus ring.
- **Selection.** Click pins; the inspector opens; the node glides 60% toward
  centre; its ego graph at depth 1 is highlighted.
- **Motion.** Settles in ~2 s; nodes enter at their type's centroid; a
  dragged node reheats and stays pinned until *Unpin* / *Re-layout*;
  double-click fits. **The tick:** `alaya_tool_invoked { tool:
  apply_distillation, outcome: success }` pulses the affected nodes twice
  and draws new edges in — `emitOutcome` appends relationship ids to
  `affected_ids` beside today's `from-type->to` labels (additive).
- **Reduced motion.** Converged before first paint; no enter, pulse or
  glide; instant fit.
- **Zoom/pan.** Wheel about the cursor, drag, pinch; 0.25×–4×; the frame is
  the pane's measured size, never the viewport.

### D4 · The inspector — graphify's detail set, honest

| Graphify | The map | Source |
|---|---|---|
| name, type, id | name; precise type + root; `id` (copyable); **realm ring**; visibility | `GraphNode` |
| community | the type's **definition**, parent, aliases | `GET /api/knowledge/types/{id}` |
| degree | relationships in / out; mentions (B4 makes them real); records by realm | `GraphNode`, dossier |
| neighbours | name · verb · basis · **support** · confidence; each row opens the edge | `Relationship` |
| the records | top 3 (kind, content, **corroboration "2 sources"**, **validity**, **source message** once A6) → the record card | `Dossier.records` |
| provenance | source, realm, first seen, last confirmed | `Relationship.provenance` |
| **audit trail** | **edge inspector:** verb + definition + `type_status`, basis counts, support (distinct sessions), confidence as corroboration, first / last supported, the **contributions** (realm, session, execution, record ids). `RelationshipInspector` + `RelationshipEvidence` reused. | `GET /api/knowledge/relationships/{id}` |
| — | **actions:** *Retype* (B2), *Merge with…* (B1), *Re-accept verb* (B3), *Retry session* (A4), **Forget** (R4, danger confirmation) | — |

### D5 · Interaction
Search by name and alias (`↑ ↓`, `Enter`, `Esc`); filters: type chips (the
legend), basis, **realm**, hide isolated, show retired verbs, scope Whole ↔
Around ⟨entity⟩ depth 1–3; physics: pause, reheat, re-layout, fit; **stats
strip**: *N entities · N relationships · N types · N isolated · N
proposals pending · corroboration N% · N sessions dead-lettered — Review*;
keyboard: nodes are `<g role="button">` with roving focus and spatial arrows,
`Enter` opens, `/` focuses search; the list below the map stays as the
guaranteed non-visual surface; `entity=<id>` deep link.

### D6 · Export — S
SVG (styles inlined), PNG (2× from the SVG), JSON (the page as served).

### D7 · Accessibility
Every node reachable and named; the inspector live; real checkboxes; the
list never removed; reduced motion complete; AA labels on both themes;
lazy like the other heavy features.

### D8 · File layout (FSD, runes)
```
features/memory/graph/
  ForceMap.svelte  graph-layout.ts  graph-store.svelte.ts  graph-style.ts
  community.ts  export.ts  GraphInspector.svelte  Legend.svelte  StatsStrip.svelte
shared/api/client (generated)  getKnowledgeGraph, graph query, status/retry, retype, merge, forget
entities/knowledge/  GraphNode, GraphStats, Realm
```
`GraphPane` keeps browse, list and history; "Show map" opens `ForceMap`.
`Neighbourhood.svelte` is kept for the centred print/export or removed once
the map covers it — the reviewer decides at D8.

---

## Part F — The dream cycle ✅ phase 1 (rehearsal) and phase 2 (Reconcile) — Resolve remains

A **dream** is a bounded run over one realm (plus a `shared` pass) that
re-reads related records *together* — by shared entities and embedding
neighbours — and does what a one-shot extraction cannot. Prerequisite:
R1 (never across wards) and X1 (the comparisons exist).

- **Trigger.** Idle ≥ 15 min **and** ≥ 3 distilled sessions since the last
  dream in that realm; daily cap per realm; operator "Dream now". A dream
  is a run on the Timeline: `source: dream`, its own session and execution
  ids, a read budget (≤ 2,000 records) and a write budget (≤ 200 derived
  records, ≤ 50 proposals).
- **Phases, in sleep's order.** *Replay* — windows of related records, the
  model shown what it already knows. *Reconcile* — X1 across the whole
  realm (what the synchronous pass missed); contradictions ("switched",
  "no longer") → `correction` candidates with targets (X2); never-recalled
  → `stale` flag. **Built** (`dream_reconcile.go`): the duplicate pass
  compares records that share an entity and PROPOSES every pair ≥ 0.80 —
  the near-verbatim included; the dream never merges or supersedes a
  first-hand record itself, the operator does; contradictions are
  read by the distillation model and become candidates that cite both
  sides — proposed, never applied; the recall clock is schema v9 and
  `stale` is a tag. The operator decides through
  `GET /api/memory/proposals` and `POST …/decide` (apply ends the older
  statement; dismiss forgets a candidate, untags a merge). *Resolve* —
  alias collisions, retype suggestions,
  clusters of `other` → a proposed type with its members as evidence.
  *Abstract* — "five mentions → one preference", episode → summary,
  community → a parent link; derived records cite their evidence, `basis:
  inferred`. *Keep the self-model current* — the consolidated profile a new
  agent reads first. *Rehearse* — per-entity briefings precomputed so recall
  at question time is cheap.
- **What it may apply itself:** corroboration (X1 merges ≥ 0.92), `stale`
  flags, derived records, briefings, embedded proposals. **What it only
  proposes:** merges, retypes, promotions, corrections of anything an agent
  or the user wrote — surfaced in the inspector and the health card, the
  operator decides. Originals are never mutated; nothing is deleted.
- **The map ticks** when a dream commits; the inspector shows "dreamed:
  generalized from these 6 records".

---

## Part G — Health

Settings › Advanced › `DistillationCard.svelte` gains **Distillation
health**: ok / dead / retry with reasons (A3), last pass, *Retry* per
session and *Retry all recoverable*, orphans marked "session gone";
**corroboration rate** (records with ≥ 2 sources — none at the time); untargeted
corrections; records per realm with *Review legacy realm*; the gate tally
per door (`endpoint_existing, endpoint_missing, unsupported,
inferred_candidate, type_mismatch, verb_refused, written`) on the
distillation outcome event; pending types with "2 / 3 votes"; dreams per
realm with their last outcome.

---

## Verification matrix

| Part | Checks |
|---|---|
| A1–A3 | `task test:shards` (fake driver) **and** `ALAYA_DRIVER=ladybug`; the live-failure fixture (`observations[14].content` as an object) succeeds; slot remap tests unchanged |
| A4–A6, R4, B1 v2, B2, D1, Q1 | contract first → `task codegen` zero drift → handlers → `task test:daemon`; conformance scenarios per route; loopback guard asserted |
| R1–R3, B4, Q2, X3 | schema v7 in `initSchema`'s order; the order lock updated; a raw v6 fixture migrates; the boot backfill is idempotent (run twice, same counts) |
| R4, A4, B1 v2, B2, F | one `alaya_tool_invoked` per operator action / dream, asserted |
| X1, X2, B8, B9, B10 | fake-driver tables per threshold and per gate door; the Ladybug suite runs the same |
| C1 | `task test:alaya:recall` floors hold; the multi-word golden set gains |
| D2–D8 | `pnpm test:unit` for layout, style, community, export; `task check:frontend`; axe; keyboard; reduced motion; both themes |
| all | `task lint`, `task gates`, `task hygiene`; `zbot-reviewer`; the AGENTS.md of every touched package in the same change; `docs/product-specs` index; the constitution's ward-deletion sentence (R3) |

## Risks and open decisions

1. **Realms are a schema and a contract change** across every read path. It is the critique's P0 and the largest slice; it ships with the backfill's counts logged and a `legacy` realm that is out of every default scope.
2. **Forget is destructive** by design (a tombstone retains content); every route is loopback, confirmed and evented.
3. **Re-queue cost** — the recoverable sessions at ~250 K characters each; the operator triggers it, in batches.
4. **X1's thresholds** were a judgment on one embedding model (0.92 / 0.80); measured against a real store's stored vectors — 0.95 to merge, 0.80 to flag, 0.86 for a correction's target (X1 above). A different embedding model re-opens them: `calibration_probe_test.go` is the probe.
5. **Promotion threshold** — similarity ≥ 0.83 (measured: rewordings 0.844–0.998, different meanings ≤ 0.817) and 3 sessions, or 2 for a single user.
6. **Renderer ceiling** — SVG to ~1,500 visible nodes; sigma behind the same store.
7. **Dream cost** — bounded per realm per day; the operator can switch dreams off.

## Out of scope
Graph algorithms beyond bounded paths; editing relationships by hand beyond
retire/retype/forget; a public or shareable graph; moving the resource index
out of `Memory`.
