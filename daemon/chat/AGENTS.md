# chat

The LEAN chat exchange (the session model, add-chat-modes): one
serialized send per CHAT-type session that appends the user message,
drives a bounded completion (with built-in tools) against the selected
provider model, persists every row (intent-before-execution), and
emits durable-first timeline events. RESEARCH sessions never run this
exchange — `SendIn`/`SendStreamIn` route them to the wired research
path (the engine pipeline; daemon wiring in boot/researchpath.go)
before the lean path begins. No agents here — the base exchange the
engine layer generalizes.

- Routing is SESSION-scoped: `SendIn`/`SendStreamIn` resolve the
  session row (`resolveSession` — the default quick chat is created on
  first use, unknown ids fail `ErrUnknownSession` → 404) and route by
  its immutable type. There is no mode field anywhere.
- Skill suggestions (`skill_suggestions.go`, U2): the daemon-owned
  `config/skills.json` — suggestions on or off, and a decision model — read on
  every send by `SkillSuggester.OfferFromRows` before scanning skills; a model
  resolves only to a loopback provider, and a failure or a slow model leaves
  the built-in ranker's order. The route lives in `daemon/server`.
- Lean composition: the `quick_chat` prompt kind (`SetPromptComposer`,
  27) — ONE system message: the persona's sections as tags and the memory
  recall inside it as `<context>` (`sysprompt.RecallBody`; the type gates
  the pipeline, never the knowledge; no `<roster>` since 31 — the one
  tool is the engine's) + the
  daemon-mounted EXTRA
  tool plane per exchange (`SetExchangeTools` — Quick Chat's guarded
  capabilities and optional card publisher) + the `## Active Ward` section when the sticky host carries a
  ward (`SetActiveWard`).
- Once a card is staged, the exchange makes one tool-free call for a
  standalone written answer. The answer, card, attachments and publication
  event commit together. Raw publish arguments stay out of replay and later
  model requests.
- `Service.SendIn` is serialized per service (sendMu); no database
  transaction spans a provider call.
- `Completer` is the seam over the providers chat client (tests inject
  scripted completions). Tool rounds capped at 6; the final round offers
  no tools and carries a request-only note on the leading system
  message (29: a model that calls a tool anyway — whatever the finish
  reason — is told once more, its dropped call shown refused in the
  retry's request alone; the send ends with words — the model's, or
  `roundsSpentAnswer` — never `fail`; the call is neither executed nor
  stored, so replay's call/result pairs stay whole). `final_round.go`.
- Failure semantics: the user row and every committed intermediate row
  persist; no final-answer row on failure; the typed provider failure is
  returned alongside the persisted user row and cursor.
- `SyncIn` pages one session's transcript for clients (page cursor =
  last delivered seq, never the database tail).
- Imports store + providers + compaction (39) + tools + eventbus + domain; never imports
  the server or any client code.

**The exchange offers its tools as definitions.** The tool set is
computed first (base provider + extra tools), then the persona is composed
as one system message; no roster section is rendered (the eino engine's
marker went with it — 30/31; the model is told what it has by the
definitions themselves).

## No meter (32)

The engine's meter — one request-only line after every step of a goal run
(`engines/einohand`, 32) — has no counterpart here: a chat exchange's
rounds carry none.

## Facade tools name what ran (24)

A tool may be a facade for others — einohand's `bash` dispatches a
`karta …` command to one of the plane's capabilities. When a tool's
`Result.ExecutedAs` is set, the exchange records THAT name on the tool
row and the `tool_call` event, while the assistant's intent row keeps the
wire name the model called (`bash`). On the one engine the chat
plane's typed tools are replaced by that one tool (the guards still
apply, as inner tools). The Quick Chat thread draws
bubbles; the Work tab shows the step — "Called bash" with the raw JSON
arguments — and typed tools' recall-hits card is not drawn for a `bash`
step (as for research); the command on the card and its
verb mapping are change 25. A replayed tool message answers each call
under the call's own name (`windowToChatMessages`), so the provider's
pair never mismatches.

**Recall.** `recall.go` passes the default realms and Quick Chat's byte limit to `sysprompt.PrepareRecall`. An incomplete excerpt cannot trigger the short recall allowance. `turn_budget.go` accounts for every dispatch, including retries and final synthesis. Explicit work retains its normal route.

**Context policy.** `prepareRound` checks the final request including tool-free notes and definitions. `ClearingPolicy` applies the selected model policy with a default 16,384-token working target for standard clearing. The hard guard uses the resolved input budget. Inner tool identities protect whole skill and attachment loads even when the wire name is bash. Only request copies carry excerpts, and `compaction_triggered` records reductions.
`history.go` marks optional historical reads for the named report question
using the authorized root window. Explicit skill picks and attachment
requests use the ordinary history policy.
