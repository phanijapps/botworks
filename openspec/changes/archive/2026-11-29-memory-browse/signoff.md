# Signoff — memory-browse

## 1. What shipped
- **Memory you can see.** A read-only browse surface over Alaya —
  contract **0.5.0**: `GET /api/memory/records` (the agent's own hybrid
  recall with its filters: keyword, vector when the producer is on, graph →
  RRF → utility blend; each hit carries its score and lanes; top-N), `GET
  /api/memory/records/{id}/history` (the revision chain walked both ways,
  bounded at 20, `truncated` judged at the chain's actual ends), `GET
  /api/knowledge/entities` (prefix, the coarse root — `other` included, so
  the unclassified entities are findable — or a precise type expanded to
  its accepted descendants; or browse), `GET /api/knowledge/entities/{id}`
  (the depth-1 dossier; a nil or non-matching anchor is 404). The wire
  schemas are defined in the contract from the domain types; every
  generated binding failure on every route is a typed 400 naming the
  parameter; `400` is declared on every bound operation.
- **Loopback-only, no-store, no driver words.** The four routes answer 403
  `loopback_only` on a bind beyond the loopback BEFORE any binding (even a
  malformed request), carry `Cache-Control: no-store` on every response
  (also when the Host guard rejects them), never log a query or a record,
  and answer a fixed message for anything but the operator's own validation
  words. The exposed-bind detector now fails closed: only `localhost` and a
  loopback IP are loopback — a wildcard, `:port` (every interface), a
  hostname or a scoped address read as exposed (a latent defect: `:8787`
  was detected as loopback).
- **The Memory view** — a main-navigation destination beside Wards with two
  APG tabs. *Search*: what an agent's `memory_recall` would find, as cards
  with provenance (who learned it, from which session — "Open session" only
  when that session is in the roster), confirmations, linked entities (→
  the Graph pane), the revision chain behind an expander, filters, the
  refine prompt on a full page. *Graph*: browse by prefix/root/precise
  type; centred on an entity: its depth-1 neighbourhood drawn (one node per
  neighbour, one edge per relationship, parallel verbs grouped) beside a
  keyboard-operable list, the records referencing it, a breadcrumb with
  back (at the root, back to the listing). Honest states (one no-match
  state, unreachable vs HTTP error, recall off/unknown, "could not refresh
  — showing the previous results"), an "as of" stamp that moves only for
  data on screen, debounced search with abort and a latest-request guard on
  every async path. In the chat's Work tab, a `memory_recall` call shows
  **the memories each call returned** (strictly parsed, never invented;
  delegated recalls too).
- **Reads below Dispatch**: `alaya.BrowseRecall` is the tool's recall minus
  the resource-index kinds; `BrowseHistory` and `BrowseAbout` apply the same
  exclusion; the server consumes a narrow `AlayaReader` bound in `cmd/zbotd`
  — `internal/server` never imports alaya. The conformance fixture seeds
  memory through the real distillation and revision paths
  (`zbotd --seed-memory`, refusing an existing database before anything
  opens or renames it); scenarios `memory.search` and `knowledge.entities`
  run on the Go driver and the web (20 scenarios).

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan, gpt-6.2-sol): 8 P1 / 2 P2 → folded; G1b: 2 P1 / 4 P2 → folded.
  The plan got smaller and more honest: top-N (the reads have no cursors),
  the history walked both ways, resource exclusion on every record-bearing
  response, loopback-only (the "like every other read" claim was false),
  wire schemas defined, discovery explicit (`other`), honest states,
  "returned by recall" not "used".
- G2 (implementation, gpt-6.2-sol): 8 P1 / 3 P2 → folded; G2b: 5 P1 / 2 P2
  → folded. The P1s: the bind detector failed open for unknown hosts; typed
  driver errors reached the client; the history could claim completeness;
  the seed could open an existing database (and the first fix looked at the
  wrong path — caught in flight); parallel edges duplicated nodes; the
  debounce was bypassed and cancellation incomplete; freshness could
  mislead; the Work tab could invent evidence.
- G2d (final, on the G2c fold-in, gpt-6.2-sol): **ready for sign-off**
  — no P0/P1; 3 non-blocking P2s folded (the aborted-lookup assertion, the
  debounce count right after 200 ms, one budget figure).
- G2c (confirmation on the G2b fold-in, gpt-6.2-sol): 3 P1 / 3 P2 →
  folded: the anchor-#20 regression test; Back/breadcrumb to another
  entity is never a refresh (a failed Back shows the failure for the
  target, never the previous entity); a late chip lookup is aborted and
  invalidated by any newer navigation; separate Graph errors; the stamp
  ordering proven under a held answer; both 403 codes documented.

## 3. Verification
- `CONTRACT_CHANGE=1 task verify` exit 0 after the final edit (stack
  stopped): gates OK, codegen zero drift (contract 0.5.0 in both clients),
  lint 0, `go test -race ./...` green, budget **29.7 s of 32** (the final edit's run), conformance
  green (incl. `memory.search` and `knowledge.entities`), svelte-check 0
  errors, Playwright **201** (13 for this change: both scenarios, every
  state, keyboard-only traversal, the rail and the drawer, axe on both
  panes in light and dark, the debounce under a paused clock, the unmount
  abort, the body-read abort, the Work tab's mixed and repeated outcomes),
  the frontend build.
- Unit: `memory-rules` (filters → params, the card model, grouped
  neighbours, the layout, the cursor, the latest guard), the bind detector
  (fails closed), the seed refusal (three layouts), the server surface
  through `Routes` (every scenario of the api-contract delta, the Unicode
  boundary, the Host-rejection no-store, the typed binding failures, a
  legacy route's JSON 400), the alaya reads on both drivers (parity on the
  keyword and graph lanes, the chain at exactly 20 and 21 from five anchors,
  the reserved anchor, the dossier filter).

## 4. Open (follow-ups)
- A `zbot memory` CLI command (the CLI verifies the surface through the
  conformance suite today).
- Live updates: no Alaya SSE topic — the view refreshes on open and on
  request with an "as of" stamp.
- Graph depth beyond 1 and traversal, relation-type proposals, rename —
  slice 3 (`distill-relations`), the next candidate.
- An operator's edit/delete path for records (agents never delete; the
  browse surface is read-only by construction).
- Bearer-backed reads for a LAN setup (today the browse routes are
  loopback-only; the recovery path is to rebind on loopback).
- The vector lane's parity is the recall pipeline's own suite (the system
  tests attach no embedder); a resource-index record cannot be seeded
  through the real path — that exclusion is proven at the alaya layer.
- The budget: 29.7 s of 32 after this slice (the two scenarios, the
  Playwright additions); the next slice should plan its shave.
