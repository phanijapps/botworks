# Findings — memory-browse

## G1 — adversarial review of the plan (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "revise before apply": 8 P1 / 2 P2 — all taken; the plan got
smaller and more honest.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | Neither advertised cursor works: recall and entity search have no cursors and truncate silently | **Taken**: top-N with the refine prompt stated in the UI; no cursor, no "More" (D-MB7) |
| 2 | P1 | History by `ids:[id]` selects one row; the chain is not followed | **Taken**: `BrowseHistory` walks `supersedes`/`superseded_by` both ways, bound 20, `truncated`; tests from either revision and an unknown id |
| 3 | P1 | The resource-index exclusion was planned for recall only; history and dossier records leak it | **Taken**: the exclusion applies to every record-bearing response; a reserved anchor is 404; tested per endpoint |
| 4 | P1 | "Like every other read" was false: GETs carry no bearer, and `:port` (every interface) is detected as loopback | **Taken**: the four routes are loopback-only (403 `loopback_only` on an exposed bind; D-MB8); the detector learns the empty host (a one-line fix with a test) |
| 5 | P1 | "Reuse the schemas" and "typed errors" were not implementable: no wire DTOs exist; generated binding failures are plain-text 400s | **Taken**: the wire schemas are DEFINED (task 0.1); `Routes()` gets an `ErrorHandlerFunc` writing the `Error` envelope for every route (D-MB11); `q` trimmed non-blank ≤ 512; `Cache-Control: no-store`; log hygiene as a scenario |
| 6 | P1 | Entity discovery and dossier semantics: `q` is a prefix; `Type` coarse vs `OntologyType` expanding; `About` returns a subject dossier on a miss | **Taken**: browse-all + the explicit root filter (`other`) + the precise filter (D-MB9); 404 on a nil or non-matching anchor; depth 1–3 default 1; bounded active records |
| 7 | P1 | The UI promised states and provenance navigation it cannot derive (empty db vs no match; health has no counts; no Timeline deep-link; Settings opens on Appearance) | **Taken**: one honest no-match state; unreachable vs HTTP error; health off/unknown; the app-owned "Open session" callback only when the session is resolvable; session-filtered browsing and Timeline jumps deferred (proposal states it) |
| 8 | P1 | The Work tab can prove "returned", not "used"; mixed turns; raw output | **Taken**: "Memories returned by recall" per call (matched by id, validated, raw/error fallback); parity claimed for the same args/limit/embedding mode only |
| 9 | P2 | Cancellation, focus and rail acceptance need concrete tests; abort reads as "unreachable"; SVG accessibility | **Taken**: abort-as-silent in `callOperation` + latest-response guards (tested with `page.clock`); rail `aria-current`, drawer, APG `aria-controls` tests; SVG `aria-hidden` with tokenized colours and a persistent status line; the list is the keyboard surface |
| 10 | P2 | The conformance fixture has no memory seed; a server-package parity test would import alaya | **Taken**: `zbotd --seed-memory <file>` (composition-side) + a deterministic seed file in the fixture; HTTP mapping with a fake reader; tool parity tests in alaya; the verification tasks named |

## G1b — confirmation of the revised plan (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "revise": 2 P1 / 4 P2 — all folded before the contract work:

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | Binding errors and the browse policy were in one task without precedence: the generated wrapper binds before any handler, so a malformed request on an exposed bind would get 400 instead of the promised 403 and miss `no-store` | **Taken**: `guardBrowse`, an outer middleware for the four route prefixes, runs before the generated wrapper; tested on both binds |
| 2 | P1 | The dossier `limit` was described as records-only; `About` applies it to records AND the neighbourhood | **Taken**: documented and tested as one shared cap |
| 3 | P2 | No real LAN recovery path stated | **Taken**: rebind/restart on loopback and open the UI locally; the CLI/TUI keep working but do not browse memory; bearer-backed LAN reads are deferred, not an override |
| 4 | P2 | The global typed-400 change affects older routes (marketplace search binds a required param without a declared 400) | **Taken**: every operation that binds a parameter declares 400 (CONTRACT_CHANGE) and a legacy regression test pins the JSON body |
| 5 | P2 | The seed was "config points at it" while the interface is a flag and the fixture launches with `-home` only | **Taken**: the conformance Driver passes `--seed-memory` and the helper refuses a home that already has an alaya database |
| 6 | P2 | The outcome parser had two owners | **Taken**: `chat-stream` owns `parseRecallOutcome`; the Memory feature has no copy |

## G2 — Definition-of-Done review of the implementation (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 8 P1 / 3 P2 groups — all folded; each fix has a test.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | Loopback-only failed OPEN for a host `net.ParseIP` cannot parse (a hostname, a scoped IPv6 address) | **Taken**: `exposedBindFor` fails closed — only `localhost` and a loopback IP are loopback; everything else (wildcards, `:port`, any non-loopback IP, anything unparseable) is exposed; `TestExposedBindForFailsClosed` (hostname, `fe80::1%eth0`) |
| 2 | P1 | Typed driver errors reached the client (`ce.Error()` passed the driver's detail; the secrecy test only injected an untyped error) | **Taken**: `writeBrowseError` — the operator's own validation words (invalid input, not found) pass, every other typed or untyped error answers a fixed message with its code; the knowledge routes' mapper is unchanged; tested with a typed error wrapping a driver detail |
| 3 | P1 | A complete 20-record chain could be marked truncated; the forward-end check reset to the anchor | **Taken**: `truncated` is judged at the actual ends — the last returned record's pointer resolves to a readable, unseen revision; the chain is tested from the oldest, middle and newest anchors at exactly 20 (whole, not truncated) and at 21 (20, truncated) on both drivers |
| 4 | P1 | `--seed-memory` opened (and could migrate) an existing database before refusing it; `ReadDir` errors read as permission | **Taken**: `seedTargetFresh` runs BEFORE `alaya.Open`, refuses a non-empty `db/`, and fails closed on a filesystem surprise; `TestSeedTargetFresh` (fresh, empty `db/`, existing, a file named `db`) |
| 5 | P1 | Parallel relationships (two verbs to one neighbour) duplicated node keys and inflated the neighbour count; the shared cap did not bound edges | **Taken**: `neighbourRows` groups every relationship under ONE neighbour (rows keyed by entity, edges by relationship id, labels offset along the line); the status line counts neighbours; the contract documents `limit` as the cap on records AND neighbourhood entities (relationships are those among the returned entities) and the conformance scenario asserts it with `limit=1`; unit test with parallel edges and a neighbour-to-neighbour edge; the Playwright dossier has a parallel edge |
| 6 | P1 | The debounce was bypassed (`run()` inside a tracked effect), the timer survived unmount, chip resolution and history had no signal/latest guard, and an abort during body parsing read as a null body | **Taken**: the refresh runs `untrack`, the timer is cleared on cleanup, `centreOn`/history carry a captured signal and a latest check, `callOperation` lets a body-read abort reach the silent-abort branch; the stale test establishes the first request is in flight |
| 7 | P1 | Refresh stamped freshness before any result; both panes reported loaded on failures; search hid prior hits; a centred graph refreshed the hidden listing; a health answer without an embeddings status read as "off" | **Taken**: the stamp moves only when a pane reports fresh data on screen; a failed call keeps the previous results with an inline "Could not refresh" line; a centred graph re-centres in place; a health answer without `memory.embeddings` is "unknown" — all in the states test |
| 8 | P1 | The Work tab could show invented recall evidence (a string score became 0, bad lanes became none) and delegated recalls were summary-only | **Taken**: `parseRecallOutcome` is strict (numeric score, known lane names, unique ids, record id and content — else raw text); child steps render their recall outcomes through the same component; tested with a page-like body and a delegated recall |
| 9 | P2 | Validation vs contract: `q` counted bytes; other declared maxima unchecked; the schema lacked the `user` source, allowed null for omitted-only fields, made the anchor and the relationship provenance optional; 500/no-store undeclared; a Host-rejected browse request skipped no-store; older path-bound operations lacked a 400 | **Taken**: every documented maximum enforced in characters; schema aligned (source `user`, optional-only fields, anchor and relationship fields required); `500` and the `Cache-Control: no-store` header declared on the four; `guardBrowse` outside `guardMutations`; `400` declared on every bound operation (16); both clients regenerated |
| 10 | P2 | Graph keyboard recovery: Back at the root was a no-op (also from a 404); the header's bubbling Enter intercepted its own buttons; browse had no loading state or refine notice | **Taken**: Back at the root returns to the listing and focuses the search; the header's shortcuts act only on the header itself; loading state and the top-24 refine notice — in the Playwright graph test |
| 11 | P2 | Checked tasks overstated coverage (no revised record in the seed, singleton history, no `ontology_type`, no cap; parity without an embedder; the stale test without a start; no axe or drawer test) | **Taken**: the seed holds a corrected record (a two-link chain, asserted oldest first), `ontology_type` and the cap are asserted; the parity test's lanes are stated; the stale test awaits the first request; axe runs on both panes in light and dark; the drawer activation is tested; tasks.md re-described |
| 12 | P2 | The rail-peek test no longer proved the placement rule | **Taken**: with the taller footer the fixture has room (≈221 px ≥ 200), so the test asserts top alignment; the flip-up branch is the reducer unit table's, stated in the test and the rule's comment |

## G2b — confirmation of the G2 fold-in (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 5 P1 / 2 P2 — all folded. (One P1 — the seed refusal
looking at `<data>/db` instead of the real database locations — was caught
and fixed in `9712dc4` before the review returned.)

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The seed refusal checked `<data>/db` | **Fixed in 9712dc4**: `<data>/alaya/db` and both legacy names, before `DataDir` renames anything; tests for all layouts |
| 2 | P1 | History could claim completeness: with 21 records and anchor #20 a full backward walk leaves no forward slot, so the omitted tip was never checked | **Taken**: each direction's END is its last walked record, or the ANCHOR when that direction was cut before its first step; anchor #20 (and #19) tested in the 21-chain on both drivers |
| 3 | P1 | Cancellation incomplete: chip resolution borrowed a signal and had no token; the history had neither; a body-read abort was swallowed | **Taken**: owned controllers + latest tokens on lookup and history (cleared on unmount); `callOperation` rethrows a body-read `AbortError`; Playwright: unmount cancels (the browser reports `net::ERR_ABORTED`), a body-read abort renders nothing |
| 4 | P1 | Freshness could mislead: missing embeddings read as off; a failed dossier refresh dropped the current dossier; a hidden listing could stamp | **Taken**: missing status → unknown; an in-place refresh keeps the dossier until the new one lands (the error shown beside it); only the visible listing stamps; the debounce test asserts the stamp follows the answer |
| 5 | P1 | Delegated recall rendered by the child's majority tool, with duplicate outcome keys | **Taken**: per ACTUAL call, outcomes keyed by position; tested with a mixed child (read + recall) and a repeated outcome id |
| 6 | P2 | Contract gaps: id length bounds unenforced; `no-store` only on 200; the browse 500 reused the filesystem-commit description | **Taken**: id bounds enforced (1–128 characters); `Cache-Control: no-store` declared on every response of the four; a browse-specific 500; a Unicode-boundary test (512 and 513 `é`) and a Host-rejection no-store test |
| 7 | P2 | Coverage claims exceeded the fixtures (the cap with one neighbour; a nil-unsafe message; parity without the graph lane) | **Taken**: the seed has two neighbours and two edges; the cap asserts ONE neighbour at `limit=1`; messages nil-safe; parity runs the keyword and graph lanes (the query names an entity) and asserts ranking equality per hit |

## G2c — confirmation of the G2b fold-in (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict "not ready": 3 P1 / 3 P2 — all folded.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The anchor #20 regression test was absent (the indices tested #1, #11, #19, #21 — all passing under the old end logic) | **Taken**: anchors #1, #10, #20 and #21 of the 21-chain — #20 is the case a full backward walk leaves no forward slot for |
| 2 | P1 | Back or a breadcrumb to ANOTHER entity was treated as a refresh: a failed Back left the previous entity on screen under the new cursor and retry target | **Taken**: only a SAME-entity refresh keeps the dossier; any other navigation clears it, a 404 always clears it; the centred view has its own error (cleared on success); Playwright: a failed Back shows the failure for the TARGET entity, retry recovers, the error is gone |
| 3 | P1 | A late chip lookup could override a newer selection (only name lookups advanced the token) | **Taken**: every newer navigation (centre, back, browse) aborts and invalidates the lookup; Playwright with a held lookup: the user's later selection stands |
| 4 | P2 | Graph alerts survived a successful retry (one error field for listing and dossier) | **Taken**: separate `listingError`/`dossierError`; the dossier error clears on its success |
| 5 | P2 | The debounce test proved coalescing, not stamp ordering | **Taken**: fetch starts counted in-page, the answer held; nothing fires before 200 ms, one request after, the stamp stays "loading…" until the held answer lands |
| 6 | P2 | The 403 descriptions omitted Host rejection (`host_forbidden`) | **Taken**: both codes documented on the four routes' 403 |

## G2d — confirmation of the G2c fold-in (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict **"ready for sign-off"** — no P0/P1; 3 non-blocking P2s, folded:
the late-lookup test asserts the held request was ABORTED (`net::ERR_ABORTED`)
before the route is released instead of sleeping; the debounce test asserts
the in-page fetch count immediately after crossing 200 ms (no extra
advance); the sign-off carries one budget figure.
