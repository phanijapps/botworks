# Design: memory-browse

## Context

Reads that already exist and are tested on `alaya.System`: `Recall`
(hybrid, lane attribution; the agent tool drops resource-index kinds
after ranking), `History` (by ids or filters, superseded included,
oldest- or newest-first, cursor), `FindEntities` (prefix match; a coarse
`Type` filter and a precise `OntologyType` filter that expands to accepted
descendants), `About` (the dossier: a resolved entity, its records, its
neighbourhood — a miss on the target falls back to a subject dossier, not
an error). Neither recall nor entity search returns a cursor today. The
contract has none of them. The shell's main area switches between `chat`,
`schedules` and `wards` (`app/App.svelte`); the right panel has Work and
Context tabs; the Work tab renders tool outcomes as raw text
(`WorkSteps.svelte`; `steps.ts` derives steps from the transcript; a
`memory_recall` outcome is the marshalled `Page[RecallHit]`). Generated
binding failures are plain-text 400s today (`HandlerFromMux` with the
default error handler). The exposed-bind detector treats an empty host
(`:8787` — every interface) as loopback.

## The contract (0.4.0 → 0.5.0, CONTRACT_CHANGE)

| Endpoint | Over | Shape |
|---|---|---|
| `GET /api/memory/records` | `alaya.BrowseRecall` | `q` required (trimmed, non-blank, ≤ 512 chars); `kinds` (CSV, enum), `tags` (CSV), `subject`, `entity_id`, `since`/`until` (RFC3339), `limit` 1–100 (default 10); **no cursor** — top-N; response `RecallHitPage` |
| `GET /api/memory/records/{id}/history` | `alaya.BrowseHistory` | the revision chain walked both ways from the anchor via `supersedes`/`superseded_by` (bounded at 20; a truncated end says so), oldest first; `HistoryPage` |
| `GET /api/knowledge/entities` | `alaya.FindEntities` | `q` → prefix (optional; blank browses), `type` = a coarse root (`other` is a valid, explicit filter — how the 26 `other` entities are found), `ontology_type` = a precise key expanded to accepted descendants, `limit` 1–100 (default 20); **no cursor**; `EntityPage` |
| `GET /api/knowledge/entities/{id}` | `alaya.About` | `depth` 1–3 (default 1), `limit` 1–100 (default 10) — **one shared cap** for the records AND the neighbourhood, as `About` applies it (documented, tested); `Dossier`; **404 when the resolved entity is nil or its id does not equal the requested id** |

- **Wire schemas are defined** in the contract from the domain types:
  `MemoryRecord`, `MemoryProvenance`, `RecallHit` (`record`, `score`,
  `lanes: keyword|vector|graph`), `Entity` (`id`, `type`, `ontology_type`,
  `name`, `normalized_name`, `aliases`, `confidence`, `mention_count`,
  `last_mentioned_at`), `Relationship` (`id`, `from`, `to`, `type`,
  `confidence`, `provenance`, `created_at`), `Subgraph`, `Dossier`, and the
  page shapes. `additionalProperties: false` on every schema.
- **The browse policy runs BEFORE the generated wrapper**: an outer
  middleware (`guardBrowse`) matches the four route prefixes, answers
  403 `loopback_only` on an exposed bind and sets `Cache-Control:
  no-store` before any binding — a malformed request on an exposed bind
  gets the 403, never a 400; tested on both binds.
- **Typed binding failures**: `Routes()` builds the generated glue with
  `HandlerWithOptions` and an `ErrorHandlerFunc` that writes the `Error`
  envelope (400 `invalid_input`, naming the parameter) for every route.
  Every operation with a bound parameter declares `400` in the contract
  (the one found missing: marketplace search — CONTRACT_CHANGE); a
  legacy regression test through `Routes` pins the JSON body on an older
  route.
- **Log hygiene**: handlers log neither the query string nor record
  content nor driver errors (status + count only); public errors carry
  the alaya typed codes, never the driver's words. `Cache-Control:
  no-store` on all four responses.
- **Generated into both clients**; the conformance manifest gains
  `memory.search` and `knowledge.entities`.

## Server

`internal/server/memory_handlers.go` over a narrow interface injected in
`cmd/zbotd` (the pattern the knowledge types surface uses; the adapter
lives in the composition root — `internal/server` never imports alaya):

```go
type AlayaReader interface {
    Recall(ctx, req domain.RecallRequest) (domain.Page[domain.RecallHit], error)       // resource kinds dropped after ranking
    History(ctx, id string) ([]domain.MemoryRecord, bool, error)                        // the chain both ways; (nil, false) = unknown or reserved anchor
    FindEntities(ctx, req domain.EntitySearchRequest) (domain.Page[domain.Entity], error)
    About(ctx, req domain.ExploreRequest) (domain.Dossier, error)
}
```

- `alaya.BrowseRecall` is the tool path's recall **minus** the resource
  kinds, placed below `Dispatch` so the agent path (host embeddings, its
  event emission) is unchanged and UI reads emit no tool events.
  `alaya.BrowseHistory` walks `supersedes` backwards and `superseded_by`
  forwards with a bound (20) and a `truncated` flag; a resource-kind anchor
  reads as unknown (404). The dossier's records are filtered too.
- Nil reader → 503 `unavailable`. Query parsing is strict (named-field
  400s); the query is never logged.
- **Loopback-only**: `exposedBind` → 403 `loopback_only` on all four
  (decision D-MB8). The detector in `cmd/zbotd` learns that an empty host
  binds every interface (`:8787` is exposed) — a one-line fix with a test.

## The UI plan (first-class)

### Where it lives

- A **main-navigation destination**: a `Memory` row in the sidebar beside
  `Wards` (`app/App.svelte` view `'memory'`; `app/Sidebar.svelte` row with
  `aria-label`, tooltip and `aria-current`; rail mode; the drawer too).
  Opening it replaces the main area like Wards does; picking a session
  returns to the conversation; the panel layout preference is untouched.
- A new FSD feature **`features/memory/`** (imports `shared/api` and
  `shared/ui` only): `Memory.svelte` (the view), `SearchPane.svelte`,
  `RecordCard.svelte`, `GraphPane.svelte`, `Neighbourhood.svelte` (the SVG),
  `memory-rules.ts` (pure derivations: filters → params, hit → card model,
  the radial layout, the keyboard model — unit-tested with `node --test`).
- In `features/chat-stream/`: `RecallOutcome.svelte` + `parseRecallOutcome`
  in `steps.ts` (the parser's ONE owner — the Memory feature has no
  copy), used by `WorkSteps.svelte`.
- **App-owned callback**: the view receives `onopenSession(id)` from
  `App.svelte`; a provenance row shows "Open session" only when that
  session is in the client's list (resolvable), otherwise plain text.

### The view's shape

```
┌ Memory ────────────────────────────────────── as of 14:02 ⟳ ─┐
│ [ Search ] [ Graph ]                  semantic recall: on │ off (reason) │ unknown
│ ┌ query …………………………………… [kinds ▾][tags ▾][subject][entity][when] ┐
│ │ ● preference 0.9  user.tooling            distilled · sess_3f [Open session] │
│ │ "Prefers concise answers with code examples"   confirmed 4×   │
│ │   entities: pnpm ↗ · tags …                ▸ history (2)       │
│ │ ● fact 0.82 …                                                  │
│ │ Top 20 shown — refine to narrow.                               │
│ └────────────────────────────────────────────────────────────────┘
Graph:  ‹ Neovim · editor ›      ← back     [ browse all ] [ type: other ▾ ]
        [ SVG: anchor centre, neighbours on a ring, labelled edges ] + list
        records referencing Neovim (3) …
```

- **Search pane**: one query box (debounced 200 ms; a new query aborts
  the previous request and a latest-response guard drops stale answers);
  filter chips (kinds multi-select, tags, subject, entity picker, time
  range); cards: kind + confidence band, content, tags, status chip
  (`superseded` muted, with its correction linked), **provenance** (agent
  name, or "distilled from session X" + "Open session" when resolvable,
  date), "confirmed N×", entity chips (click → Graph centred), a
  **history** expander (the chain; "chain truncated at 20" when it is).
  A full page says "Top N shown — refine to narrow." (no cursor).
- **Graph pane**: **browse mode** (no query: the first entities, any
  type) with the coarse-type filter (`other` by default? no — all types,
  with `other` one click away) and the precise-type filter (expanded);
  centred on an entity: header (name, root + precise type, aliases,
  mention count), the **depth-1 neighbourhood** as an SVG radial layout —
  anchor at the centre, neighbours on a ring sorted by name, edges
  labelled with the verb, opacity by confidence, arrowhead from → to;
  tokenized fill/stroke only — plus the **records referencing it** below;
  a breadcrumb with back; the neighbour **list** (the accessible
  alternative and the keyboard surface). Neighbours ≤ 24; "open" re-centres
  and moves focus to the new header; a persistent status line (not a
  transient live region) says what is centred and how many neighbours.
- **Work tab (chat)**: "Memories returned by recall" — each `memory_recall`
  call (matched by call id; mixed turns handled per call) renders the
  successful page it returned as chips (content, score, lanes) after
  validating the JSON shape; empty reads "no memories matched"; a
  malformed or error outcome keeps the raw text. Parity with the view
  holds for the same args, limit and embedding mode — not across filters
  or a historical run.

### States (explicit, never fixtures)

| State | Looks like |
|---|---|
| loading | skeleton rows; the stamp says "loading…" |
| no memories match | "No memories match '…'" + the active filters + "clear filters" (the one honest empty state — an empty database is indistinguishable from a miss and is not claimed) |
| daemon unreachable | "daemon unreachable" + the transport's message + "retry" (distinct from an HTTP error, which shows the daemon's typed message) |
| semantic recall off / unknown | a quiet notice from `/healthz` (`memory.embeddings.reason`: `cold_cache`, `init_failed`, `no_model`) — results are keyword/graph only; "unknown" when health is unreachable |
| refetch failed | last data kept; an inline error with the daemon's message |

### Keyboard and screen reader

- The Search/Graph tabs follow the **APG tabs** pattern (roving tabindex,
  ←/→ wrap, Home/End, activation follows focus; `aria-controls` wiring
  tested).
- The neighbourhood's **list** (`role="list"`, items "Name — verb —
  direction") is the keyboard surface: ↑/↓ move, Enter opens (re-centres;
  focus moves to the header), Backspace/Alt+← goes back; the SVG is
  `aria-hidden` and mirrors the list. The status line is a persistent
  region (no transient `aria-live` churn on every re-centre).
- Semantic tokens only (`no-literal-colours`); focus visible; targets
  ≥ 24 px; axe runs in real-timer tests; debounce tests use `page.clock`.

## Conformance and tests

- **The fixture's memory seed**: the conformance daemon is a fresh home
  with no model; the composition root gains `zbotd --seed-memory <file>`
  (a JSON of records/entities written through `alaya` at start — a
  composition-side helper, never a server import; it refuses a home that
  already has an alaya database), and the conformance `Driver` passes the
  flag when it launches the fixture, pointing at a deterministic seed
  file under `internal/apiconformance/testdata/`. Scenarios assert
  through the generated client only.
- **Server**: HTTP mapping with a fake `AlayaReader` (no alaya import in
  the package); typed binding failures through `Routes`; the 403 on an
  exposed bind; the `:port` detector.
- **Alaya**: `BrowseRecall` parity with the tool for the same args and
  limit (fake embedder); `BrowseHistory` from either revision, the bound,
  a reserved anchor; the dossier's record filter.
- **Frontend**: unit (`memory-rules`, the outcome parser, the keyboard
  model, cancellation guards); Playwright with the API stubbed (both
  scenarios, the states, keyboard-only traversal, rail `aria-current`,
  drawer navigation, the tabs' `aria-controls`); axe in separate
  real-timer tests; the Work-tab recall rendering with mixed, empty and
  malformed outcomes.

## Decisions

- **D-MB1 Read-only.** GETs only; no mutation affordance.
- **D-MB2 The search box is the agent's recall.** Same pipeline, same
  filters, same post-ranking resource drop, same lanes — for the same
  args and limit and embedding mode.
- **D-MB3 Provenance is the trust surface.** Who learned it, from which
  session, when, how often confirmed; the revision chain one expander
  away (walked both ways, bounded, honest about truncation).
- **D-MB4 The graph is depth 1 and drawn by us.** ≤ 24 neighbours, a
  radial layout in pure TS + SVG with tokenized colours, a list
  alternative for accessibility; no graph library; traversal is slice 3.
- **D-MB5 "Returned by recall", not "used".** The Work tab proves what a
  call returned; it does not claim what the model relied on.
- **D-MB6 No live push.** Refresh on open and on request with an "as of"
  stamp; an Alaya SSE topic is a recorded follow-up.
- **D-MB7 Top-N, no cursors.** The reads have none; a full page is a
  prompt to refine, stated in the UI, never a silent cut.
- **D-MB8 Loopback-only.** On an exposed bind the four routes answer 403
  `loopback_only`, enforced before any binding: the corpus is the user's
  most sensitive data and the GET policy has no bearer. The recovery path
  on a LAN setup is to rebind or restart the daemon on a loopback address
  and open the UI locally; the CLI and the TUI keep working on the
  exposed bind but do not browse memory. Bearer-backed LAN reads are
  deferred, not an override.
- **D-MB9 Discovery is explicit.** Browse-all with the coarse root filter
  (`other` included) and the precise type filter (descendants expanded);
  a dossier is 404 on a nil or non-matching entity — never a subject
  fallback mistaken for the entity.
- **D-MB10 The UI's recall is not an agent's.** Reads stamp nothing and
  take no agent provenance; no new `MemorySource` value.
- **D-MB11 Generated binding failures are typed.** One
  `ErrorHandlerFunc` in `Routes()` writes the `Error` envelope for every
  route — the contract's error shape, end to end.

## Risks and their answers

- **A wrong memory is now visible** — the point; the correction path
  stays with `memory_revise` and the operator's read of it is the review
  loop. An operator delete/edit is a separate change.
- **Stale answers** — abort + latest-response guard on every async pane;
  unmount cancels.
- **Large graphs / corpora** — depth 1, ≤ 24 neighbours, top-N with the
  refine prompt, `Cache-Control: no-store`.
- **The budget** — glue over tested reads; one Playwright spec more; one
  GET round-trip per conformance scenario.
