# Signoff — contract-parity

## 1. What shipped
- `contracts/openapi.yaml` (CONTRACT_CHANGE=1): `ChatExchangeFailure` — a
  standalone schema and response, used only by the sync send's 502 (the
  exchange with `error` present and typed); `is_warden` required on
  `Session` and `SessionSummary`; the sessions `cursor` documented as
  `next_cursor` pass-through (unreadable → typed 400); the events
  endpoint's 404 before any stream header. Regenerated: both Go bindings,
  the TS schema — zero drift.
- Handlers/store: `store.IsWardenID` (the mint's inverse, by prefix);
  the marker set at all four construction sites; the events existence
  check as the first statement (the `(nil, nil)` convention of
  `db.Session`); the cursor bounded to 32 bits (a wrap-around panic
  closed); the SSE stream in `events_handlers.go` (rule 1.1).
- Clients: the web entity pages with `next_cursor`, reads `is_warden` in
  the entity and `Chat.svelte`; `zbot sessions watch <unknown>` is the
  typed 404 (the idle hint is for quiet sessions).
- The manifest: 16 scenarios / 9 gaps (four closed); three scenarios
  added; both chat titles corrected; the coverage sets updated.
- Docs: `cli.md`, `backend/AGENTS.md` ("The Second-Client Test": closed
  vs open), `cmd/zbot/AGENTS.md`.

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 3 P1 / 12 P2 → fixed (the `allOf` shape, the shared 502
  response, the second warden derivation, the order-dependent scenario).
- G2 (DoD): 2 P1 / 5 P2 → fixed (the stale comment; CancelSession's
  untested marker).

## 3. Test evidence
Server: the warden marker on list/detail/state, the events 404, the
cursor bounds (3 new tests; the two legacy stream tests now create their
session rows). Store: `IsWardenID` + the mint. The suite: 16/16 under
`-race` in both packages — the flipped chat assertion (typed
code/reason/message, rows + cursor present), `events.opens` on its own
session, `events.unknown-session` 404, `session.warden-marker` across
list/detail/state/cancel (a ward directory created in the fixture's
vault), `sessions.cursor` 120 sessions paged with `next_cursor` + three
bad cursors 400. Frontend: `sessions.spec` 13/13 with the mock row's
`is_warden`; the coverage test 4/4.

## 4. Verification
`CONTRACT_CHANGE=1 task verify` with the dev stack stopped, 2026-11-29
22:18, on the final tree: gates OK; codegen ×2 zero drift; vet/gofmt;
golangci 0; Go suite under `-race`; budget 30.6 s; the conformance suite
under `-race`; chitta LadybugDB; build; svelte-check 0; unit 63/63;
Playwright 178. Exit 0 — the final run after the G2 fixes and the
scenarios split (`scenarios.go` + `scenarios_parity.go`, rule 1.1).
Stack restarted.

## 5. Archive + audit
`openspec archive contract-parity -y`; `api-contract` MODIFIED ("Chat
send endpoint", body byte-identical, one scenario amended) + ADDED (3
requirements, 3 scenarios); `openspec validate --specs`.

## 6. Accepted limitations
- The sessions cursor stays a decimal offset server-side (documented as
  opaque to clients; making it truly opaque is a later daemon change).
- The quick-chat `default` row is created by the first message, so its
  events stream — like its detail endpoint — is a 404 until then.
- Nine gaps remain, assigned: `daemon-parity-2` (home flag, extension
  discovery, shutdown, tokenizer cache) and `web-replay-parity` (the five
  replay/analysis/transcript gaps).
