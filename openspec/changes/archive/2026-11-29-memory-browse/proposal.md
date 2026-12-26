# Proposal: memory-browse — memory you can see

## Intent

Make Alaya's memory and knowledge graph **visible to the operator**. Two
slices (`memory-recall-embeddings`, `knowledge-ontology`) taught the
system to remember, recall and type — and none of it can be looked at:
the contract has no endpoint for memory records or knowledge entities
(`/api/knowledge/types` is the registry only), the frontend has no memory
view, and a recall in the Timeline shows as `alaya_tool_invoked
{tool, outcome}` — never *what* was recalled. The operator cannot check a
wrong memory, see what a session taught, or follow an answer back to the
records behind it.

This change adds a **read-only browse surface**: four GET endpoints over
the reads that already exist and are tested on `alaya.System` (hybrid
recall, the revision chain, typed entity search, the dossier), and a
**Memory view** in the shell — a main-navigation destination with two
panes (Search: records with provenance; Graph: entities and their
neighbourhood) — plus, in the chat's Work tab, the **records a recall
returned** in a turn, rendered from the recall's own tool outcome. No new
intelligence, no writes, no migration.

## What changes

- **Contract 0.4.0 → 0.5.0** (CONTRACT_CHANGE): four bounded, read-only
  endpoints — `GET /api/memory/records` (the agent's hybrid recall with
  its filters; top-N, no cursor), `GET /api/memory/records/{id}/history`
  (the revision chain walked both ways, oldest first), `GET
  /api/knowledge/entities` (prefix search, a coarse root filter, a precise
  type filter that expands to accepted descendants, or no filter to browse;
  top-N), `GET /api/knowledge/entities/{id}` (the depth-1 dossier). The
  wire schemas (`MemoryRecord`, `RecallHit`, `Entity`, `Relationship`,
  `Dossier`) are DEFINED in the contract from the domain types; generated
  binding failures become typed 400s; responses carry `Cache-Control:
  no-store`.
- **Server**: a narrow `AlayaReader` interface injected from `cmd/zbotd`
  (the plugin boundary holds); handlers in `internal/server`; the
  daemon-internal resource-index kinds are excluded from **every**
  record-bearing response (recall, history, dossier); the four routes are
  **loopback-only**: on an exposed bind they answer 403 `loopback_only`
  (the memory corpus is the user's most sensitive data; the operator on
  that machine still has the CLI and the TUI). The exposed-bind detector
  learns that `:port` (empty host) binds every interface (a latent defect).
- **Frontend**: a `memory` feature (FSD: `features/memory`) — the Memory
  view with Search and Graph panes, honest states, keyboard and
  screen-reader parity, a depth-1 SVG neighbourhood with a list
  alternative (no graph library); a new main-navigation row (desktop
  shell). In `features/chat-stream`, `memory_recall` steps render the
  records the call returned (validated; raw/error fallback) instead of
  raw JSON.
- **Conformance**: scenarios `memory.search` and `knowledge.entities`
  on both clients, against a deterministic memory seed the composition
  root writes for the fixture daemon; the CLI stays contract-only.
- **Docs**: `docs/development/cli.md`, `docs/product/product-context.md`,
  `docs/architecture/memory-graph-ladybugdb.md`, `backend/alaya/AGENTS.md`,
  `frontend/AGENTS.md`.

## Why this, why now, why so small

- **The results already exist** — 1,172 records, 83 entities, 69
  relationships on this machine — and are invisible. Visibility turns two
  slices of work into something the operator can use and judge, and turns
  data-quality problems (26 `other` entities, seven retired labels in
  use — both findable through the coarse filters) into visible tasks.
- **Read-only**: no cap semantics, no migration, no distiller change, no
  review of data safety — the review rounds are about the contract shape
  and the UI. Every read exists; the handlers are glue.
- **It is the precondition for slice 3** (`distill-relations`): the
  relationships and their missing evidence become visible before they
  are grown.

## What this slice does not promise (recorded, not forgotten)

Browsing is **top-N** (the recall and entity reads have no cursors today;
a full result is a prompt to refine, not a silent cut). "Memories returned
by recall" in the Work tab proves what a call returned, not what the model
used. Provenance opens the source session only when that session is in
the client's list (no Timeline deep-link). No live push (no Alaya SSE
topic). No edit or delete from the UI (agents never delete; the
operator's delete path is a separate decision). No graph depth beyond 1, no
traversal, no relation-type proposals or rename (slice 3). No `zbot memory`
command.
