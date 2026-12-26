# alaya

Alaya is the core the harness uses to
continuously evolve: one capability holding two first-class domains —
**memory** (experiential, subject-centric records about the user) and
**knowledge** (the entity/relationship graph of the user's world) — in
ONE LadybugDB database at `<data-dir>/alaya/` (default
`~/.zbot/data/alaya/`), disjoint from `zbot.db` (conversations only;
alaya never reads or writes it).

## Responsibilities

- Implements `domain.MemoryStore` + `domain.KnowledgeGraph` (kernel seams
  in `zh/domain/memory.go`).
- Exposes the eight agent tools (`memory_remember`, `memory_recall`,
  `memory_revise`, `memory_history`, `knowledge_connect`,
  `knowledge_find_entities`, `knowledge_about`, `knowledge_schema`) through one
  `Dispatch(ctx, tool, args, hostctx)` — transport-neutral (identical
  schemas in-process and over MCP later).
- A rejected write names the accepted shape (26): an unknown top-level
  field error lists the payload's fields (`DecodeAlayaWrite`), and a
  missing or mis-shaped `observations` names the key and the array of
  `{kind, content}` objects under it — never "pass an ARRAY" alone, which
  the layer above refuses.
- Evidence-aware writes: contribution-identity idempotency, converging
  confidence `c' = c + (1−c)·α`, `ignored_superseded` (corrections are
  never resurrected), revisions inherit kind, agents never delete.
- One `AlayaToolInvoked` timeline event per tool call (best-effort).
- Conversations never write alaya directly: session content arrives only
  as distilled artifacts from the distillation job through the trusted
  seam (`source: distiller`).

## Boundaries

- Only `alaya/internal/ladybug/` imports `github.com/LadybugDB/go-ladybug`
  (cgo, vendored at `third_party/go-ladybug` via go.work + replace).
- Imports only kernel packages downward (`zh/domain`,
  `shards/engine/config`, `zh/eventbus`, `shards/tools`); no kernel
  package imports alaya — the composition root (`cmd/zbotd`) wires it.
- Tool inputs never carry `id`/`provenance`/`status`/timestamps/
  `mention_count`/`last_confirmed_at`/`embedding` — host-assigned, agent
  attempts are `invalid_input`.

## Agent tool plane

`System.ToolProvider(fallback)` exposes the eight tools on the kernel
`tools.Provider` seam (`engine.go`); `alaya.HostContextKey` is how a
caller stamps session/execution/agent identity into the call context —
missing fields fall back to the configured default (source: agent,
root). The composition root merges builtin + alaya via
`tools.Multi`.

## Distillation markers and seam events

`MarkDistilled`/`DistillationMarkers` persist the distiller's
per-session checkpoint in alaya's metadata (`distilled:<sessionID>`,
attempts + dead-letter). Trusted-seam writes (`Remember`/`Revise`/
`Connect`) emit exactly one `AlayaToolInvoked` event ONLY when
`source == distiller`; the agent/user path emits via Dispatch — one
event per logical operation either way. Entity upserts do NOT emit
(deliberate: they are idempotent merge steps, not evidence writes).

## Entrypoints

- `alaya.DataDir(dataDir)` — THE resolver of the database directory
  (`<data-dir>/alaya`): it performs the one-time rename of the most
  recent legacy directory present — `<data-dir>/khosha`, else
  `<data-dir>/chitta` (rename-chitta-khosha D-K3, rename-khosha-alaya
  D-A3; the daemon has no lock — stop every daemon, including air and
  `go run`, before the first start of the renamed build; a legacy
  directory left next to `alaya/` is reported by `LegacyDirs` and the
  daemon logs it, never removes it). Never join the path by hand.
- `alaya.Open(dir, Options)` — open/create the database at the resolved
  dir, returns the `*System` implementing both seams. At open, a
  pre-rename database's meta table (`KhoshaMeta` at v3, `ChittaMeta` at
  v2) is renamed to `AlayaMeta` (graph schema v4: one `ALTER TABLE …
  RENAME`, the copy-and-drop fallback only if the target already exists)
  BEFORE anything reads meta.
- `alaya.Tools()` / `alaya.ToolNames()` — the closed tool inventory.
- `System.Dispatch` — single entry for tool calls.

## Recall pipeline (add-chitta-recall-quality, archived under the former name)

Native lanes → RRF (config weights) → utility blend (recency ⊕
confidence ⊕ mentions) → rerank (pluggable; degraded until fastembed-go
ships a reranker) → MMR (λ, over stored embeddings). Keyword lane =
native Okapi BM25 (FTS extension, Porter stemmer) over
`normalized_content`; vector lane = native vector index over the fixed
`FLOAT[E]` embedding column (schema v4; v1, v2 and v3 databases migrate at open).
The background producer (fastembed-go, bge-small-en-v1.5) embeds
records and queries; its failure degrades to keyword+graph recall,
never an error. Tuning lives in `alaya.recall.*` config; the golden
harness (`alaya/internal/recalleval`, `task test:alaya:recall`)
gates recall-affecting changes with nDCG@10/MRR@10 floors.

## The knowledge ontology (knowledge-ontology)

- **Types are data**: `OntologyType` (id "kind:key", key, name,
  definition, aliases, parent_key, status proposed|accepted|retired,
  origin seed|legacy|proposal|user, revision) and `TypeProposal` (one per
  type per session — the evidence); schema v5 in `ladybug/ontology_store.go`
  + `ontology_write.go`. Never a table per learned type.
- **The rules live in the service** (`ontology.go`, `ontology_proposals.go`):
  typed writes resolve an accepted type by key, name or alias and refuse
  anything else with the accepted list; refinement is narrow (an accepted
  ancestor narrows to the named accepted descendant — never a sibling,
  never bulk); proposals are evaluated with READS only (snake_case name,
  bounded definition, accepted same-kind parent, acyclic, depth ≤ 3,
  unique within the kind); a vote per distinct session matching name +
  parent + definition; the third matching vote promotes within the
  accepted cap (128; 64 pending); the operator's accept/retire carry
  typed refusals (`*OntologyRefusal`).
- **The distiller's single transaction** (`apply.go` + the driver's
  `ApplyDistillation`): `s.mu` is held through preparation AND the driver
  commit (the event is published after the unlock — no decision can move
  the registry underneath a batch). `prepareDistillationLocked` does
  everything with reads — the marker through the driver-locking `Distilled`
  (the transaction rechecks through `DistilledLocked`); the proposal cap
  is enforced here (the fourth and later proposals are refused by name,
  no vote written); an omitted entity that already exists gets no link
  from the batch under ANY spelling — the gate is the resolved id
  (mentions and relationships dropped, reported); (an undeclared type is a `*domain.UndeclaredTypes`
  BEFORE any write; observations prepared with an overlay of the entities
  about to exist); the batch carries the registry writes; the driver
  commits votes → accepted types → entities → observations →
  relationships → the marker in ONE transaction (a dangling endpoint
  fails the batch and the real driver rolls back); every entity
  assignment — new rows too — is rechecked after the batch's own
  promotions, so a batch prepared before a retirement is refused at
  commit. `UpsertEntityByName`, `UpsertEntity` (the service's typed write
  with a resolved reference — `EntityUpsert.ID` is looked up FIRST, then
  the normalized name; an upsert by an alias or an id bumps the row,
  never a duplicate) and the batch share `upsertEntityLocked`: one
  upsert implementation. Every refused, capped,
  omitted or skipped item is reported in the outcome's `Proposals` lines
  and the worker logs them; `affected_ids` are the committed record and
  entity ids plus the relationship type labels. ONE outcome event.
  Marker rule: a success or a dead-letter is terminal; a failed-attempt
  marker (`attempts > 0`, not dead) is retryable and is replaced by the
  success on commit. Relation-type proposals are refused at the service
  boundary (slice 3).
- **Decisions** (`ontology.go`): accept applies to a `proposed` type or a
  retired/legacy name the operator has reviewed (the legacy definition
  promises it) — after revalidating the result: every ancestor accepted
  (`ancestor_not_accepted`), no key/name/alias collision with an accepted
  type of the same kind under THE resolver's rule (`shards/memory/typeref`;
  `name_collision`) — typed refusals (409s);
  retire to an accepted non-seed type without live children. The accepted-cap block is persisted as a proposal row with
  `session_id = accepted_limit` — sticky, so a later vote cannot
  auto-promote a blocked candidate; the operator decides.
- **Seeds**: the seven entity roots and ten relation roots with
  definitions (`ontologyRoots`); legacy names register verbatim as
  retired entries (frequency is not approval).

## The browse reads (memory-browse)

`browse.go` is the operator's read surface — the agent's reads, minus what
an operator must never see by accident, all BELOW `Dispatch` (no tool
event, no agent provenance; the producer embeds the query itself):
`BrowseRecall` (the tool's recall minus the resource-index kinds, dropped
after ranking), `BrowseHistory` (the revision chain walked both ways
through `supersedes`/`superseded_by`, bounded at 20 with `truncated`, a
reserved anchor reads as unknown), `BrowseAbout` (the dossier minus the
resource kinds). The server consumes them through a narrow `AlayaReader`
bound in `cmd/zbotd` (`alaya_reader.go`); the routes follow the GET policy
of every other read (memory-browse-exposed; `no-store` always).

## The embedding producer (memory-recall-embeddings)

- **Two artifacts under the home, fetched once by `zbotd --setup`** (the
  CLI's `zbot daemon setup` runs it as a child; the daemon itself never
  downloads): the ONNX Runtime library (`ort.go`: Microsoft's official
  NuGet package, ≈112 MB for every platform, digest-pinned; extracted to
  `<home>/data/cache/onnxruntime/<ORTVersion>/<os>-<arch>/`) and the model
  (`embed.go`: Hugging Face `BAAI/bge-small-en-v1.5` — its raw ONNX
  export saved as fastembed's `model_optimized.onnx` plus the four
  tokenizer/config files, each digest-pinned; fastembed-go's own
  downloader points at a bucket that no longer serves the models).
  `UseORTLibrary(home)` points the runtime at the provisioned library
  before any embedder is built.
- **A cache is warm only when complete** (`EmbedModelCacheWarm`: every
  file fastembed OPENS, non-empty — `model_optimized.onnx`,
  `tokenizer.json`, `config.json`, `tokenizer_config.json`,
  `special_tokens_map.json`), and `FetchModel` stages into the cache,
  verifies each digest, smoke-embeds through the staged copy, and only
  then moves the artifact into place. A corrupt or partial artifact is
  `init_failed`/cold in health, never a false `on`.
- **The worker drains**: the first batch at start, consecutive batches
  while full (≤ 64 ticks), then the 30 s cadence; a batch the model
  rejects is embedded one by one so one poison record never stalls the
  rest. `Close` stops the worker and WAITS for a batch in flight (the
  driver stays open under it); the embedder's MODEL is deliberately not
  closed at shutdown — a recall's `EmbedQuery` may be in flight and the
  runtime's `DestroyEnvironment` unloads the library under live sessions
  (process exit reclaims it).
- **Two defects the real model exposed, fixed at the source**: the
  LadybugDB vector index returns rows in INSERTION order with correct
  distances — the lane had ranked by insertion since it was built (the
  real cause of F-30); and MMR replaced the fused relevance with the raw
  cosine on a different scale — it now uses the normalized fused score
  as relevance and the embeddings only for diversity.

## Engine extensions

FTS + VECTOR extensions load at Open from `third_party/ladybug-ext`
(vendored by `task setup:alaya`; pre-dlopened deterministically — the
daemon never downloads at runtime). ALGO stays for the graph-accuracy
change. Launch note (since 04): the vendored dir resolves beside the
driver module via `go list -m` from the cwd — a module that carries the
replace (the daemon's, the product's) finds it; a binary shipped
elsewhere relies on `~/.lbdb/extension/<version>/` (task setup:alaya) or
`alaya.extension_dir` in config, which the composition root wires
(daemon/boot/mount.go).

## Composition

`cmd/zbotd` opens alaya at startup per the `alaya:` config section
(local provider → LadybugDB at `<data-dir>/alaya/`). Consumers
(distillation job, briefing middleware, embedding producer) attach in
later changes.

## Testing

`go test ./alaya/` runs the suite against an in-memory fake driver;
`ALAYA_DRIVER=ladybug go test ./alaya/` runs the SAME suite plus the
E2E suite (restart persistence, concurrency, data-dir isolation,
dimension mismatch, sparse pagination) against the real LadybugDB
driver. Both must pass.
