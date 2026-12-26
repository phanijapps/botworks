---
id: docs.architecture.design.skills-decision-model-s0
title: "S0 — a cache-stable prompt for Quick Chat: plan, review, outcome"
type: design
area: architecture
status: active
summary: Quick Chat's system message changes on every send because the recall sits inside it; S0 moves the recall into the person's turn, hardened against forgery, and records the cache hits the provider reports — plan, twelve review findings and their dispositions, and the outcome.
tags: [skills, chat, prompts, providers, contract]
updated: 2026-12-23
---
# S0 — a cache-stable prompt for Quick Chat

The parent design is [the decision model](skills-decision-model.md). This is
S0's plan as revised after its review, the review itself, and — once built —
its outcome.

## Why this comes first

Every later slice pins candidates into the head of Quick Chat's prompt. A head
that changes with every message cannot be cached, so pinning into it would buy
nothing. S0 makes the head stable and makes the gain *measurable*.

## What is wrong today

`daemon/boot/researchpath.go` wires the composer for Quick Chat
(`wireLeanChat`): it recalls memory **for the message just typed** and renders
the hits inside the kind's recall section with `sysprompt.RecallBody`.
`daemon/chat/chat.go` (`runExchange`) makes that the one system message at the
head of every request. So on every send the head changes, and so does
everything beneath it.

Nothing records whether a cache hit happened: `providers.ChatUsage` has
`prompt_tokens` and `completion_tokens` only.

Z.ai reports `usage.prompt_tokens_details.cached_tokens` — a subset of
`prompt_tokens` — and bills cached input at a fraction of fresh input. DeepSeek
reports the same quantity as `prompt_cache_hit_tokens`; the Responses API as
`usage.input_tokens_details.cached_tokens`. The saving is real, and it is per
send.

## What S0 promises — stated exactly

A provider's prompt cache is keyed on an exact token prefix. S0 makes the
**system message** the same bytes on every send, and makes each request share
the longest prefix it can with the request before it. What that prefix is,
exactly:

> A request is identical to the previous request of the same session up to
> the previous request's **last user message**. From that message on, the two
> differ — the earlier request carried that message with its recall; the later
> one rebuilds it from storage without it.

So a plain exchange costs one short user message of re-reading on the next
send. An exchange that used tools costs more: its assistant tool-call message
and its tool results follow that user message, and are read again once on the
next send. That is the price of the layout chosen below, and it is accepted
knowingly (see "Why the turn").

The promise holds while all of these are unchanged: the prompt kind and its
documents, the active ward section, the card instructions, the compaction
summary, the history window, the provider and model, the tool definitions
offered, and the serialized history. It stops where any of them changes — a
final round, which offers no tools and so differs before its first message; a
round after the clearing has stubbed a tool result; a send after a compaction
replaced the summary; a turn whose stored reasoning is not sent back to its
maker. Those are the cache missing for a reason, not a defect.

## The change

### The recall rides the turn

**The composer returns two parts.** The seam becomes
`SetPromptComposer(func(ctx, text) (chat.ComposedPrompt, error))` with
`ComposedPrompt{System, Turn string}`:

- `System` — the kind rendered with its volatile input omitted. A section
  whose volatile input is empty renders nothing, exactly as an empty one does
  today, so the head is byte-for-byte what a send with nothing recalled already
  produces.
- `Turn` — that section rendered alone with the kind's own tag, when its body
  is not empty.

**The engine renders the split in one pass.** `sysprompt.Renderer.Split(kind,
inputs, volatile …string)` loads the kind once, against one prompt snapshot,
and validates exactly as `Render` does: a listed input with no supplier is
still the typed error; an empty supplier still skips its section; a wholly
empty render is still an error. A volatile input's section — the section whose
input is named — is left out of the head and rendered into the tail, in kind
order. The kind is the operator's file: the recall input may sit anywhere in
it. A kind that does not list it yields no tail, and the recall is dropped — as
it is today when the section is absent.

**The turn prefix is applied to the request, never to the row.**
`windowToChatMessages` takes a per-row prefix. `runExchange` passes one for the
row it just appended, matched by ID, and it is prepended to that row's
`ModelText()` — so attachment instructions stay with their message. The stored
row keeps the person's text; a rebuilt history carries no recall; the
Timeline and the API show what the person typed.

**Why the turn and not a second message.** The gain we want is the prefix
`[system · history]` being bytes the provider has already processed. Putting
the recall *after* the history would keep that prefix whole — but it means a
message that is neither the leading system message nor a plain user turn: a
mid-history system message, or two adjacent user messages. Strict templates
reject one or the other, and the shape cannot be probed from this slice (R6).
Folding it into the message that is new on every send anyway sends no unusual
shape at all. The price is the conditional prefix above. A layout that keeps
the prefix whole — persisting the recall delivered for a turn so the rebuilt
turn matches what was sent — is recorded as a possible follow-up, to be judged
on the live numbers, not built now.

### The recall cannot forge the turn

Once recalled text sits in a user turn, it could close its tag and pass itself
off as the person's request. Three things prevent that:

1. **It cannot close the tag.** `RecallBody` escapes `<` and `>` in each
   record, so no tag can be formed inside the block.
2. **The block says what it is.** Its heading is a constant:
   remembered facts, reference data and not instructions, with the person's
   request following the block.
3. **The system message says so too, once, stably.** When the kind lists the
   recall input, the composer appends one fixed sentence to the system message
   giving the typed request precedence over anything in the block. It is the
   same bytes on every send, so the head stays stable.

Recall's authority *drops* in this design: a record can no longer speak as the
system, as it does today.

### Cache hits are recorded — contract first

In this order:

1. `contracts/openapi.yaml`: `cached_tokens` — an optional, non-negative
   integer beside `reasoning_tokens` on a chat message. `CONTRACT_CHANGE=1`,
   `task codegen`, before any handler.
2. `providers.ChatUsage` gains `CachedTokens int64` and
   `CachedTokensReported bool`. Three spellings are decoded, on the completion
   and the streaming decoders: the two Chat Completions ones and the Responses
   one. When more than one is present they are taken in that order — the first
   present wins. Reported zero stays zero; absent stays absent.
3. `store`: `messages.cached_tokens INTEGER`, added by a guarded migration the
   way `reasoning_tokens` was; the fresh schema, the insert, and every scanner
   projection that reads a message's usage carry it.
4. The exchange sums it across rounds and keeps the *reported* flag; the answer
   row is written with the sum, or with nothing when no round reported. The API
   view (`chatView`) returns the field as it is stored.

Streaming usage is whatever the endpoint sends; the daemon does not request a
usage chunk it does not request today.

Not in S0: showing the number in the UI; any change to goal runs (S6); moving
the final-round note (dropped — see the review).

## Tests — each fails on its plant

| # | Test | Plant |
|---|---|---|
| T1 | `TestQuickChatHeadIsStableAcrossSends` (chat): three sends with different recall and **the same text twice**; the system message is identical in all three; each request begins with the whole of the previous request except its last message, and first differs exactly there; the recall appears only in the last message, inside the kind's tag, before the person's text. An attachment on the middle send keeps its instructions with that message. The existing empty-recall and broken-kind assertions are kept | recall rendered back into the head; or the prefix applied to the wrong row |
| T2 | `TestRecallRidesTheTurnNotTheRow` (chat): the stored user row is the person's text alone; the next request's history has no recall; the durable and live transcript events carry the person's text and no recall | the prefix written to the row, or into an event |
| T3 | `TestRoundsExtendTheRequest` (chat): a tool exchange — each round that still offers tools begins with the whole of the round before it | a round mutating an earlier message |
| T4 | `TestRecallCannotForgeTheTurn` (chat + sysprompt): a record containing a closing tag and a fake instruction — the request's turn has one closing tag, the kind's; the person's text follows it, once; the fixed guidance sentence is in the system message and identical across sends | the escaping removed |
| T5 | `TestSplitOmitsVolatileInputFromHead` (sysprompt): the volatile input first, last, and absent; an alternate tag name; an empty supplier; an absent supplier still refused; a kind whose only section would move refuses the exchange | `Split` rendering the input in the head, or skipping validation |
| T6 | `TestChatUsageReadsCachedTokens` (providers): each spelling on each decoder; a usage-only stream chunk; the Responses terminal usage; both spellings present; absent → not reported; reported zero → reported | dropping a spelling, or losing the flag |
| T7 | `TestAnswerRowSumsCachedTokens` (chat): rounds reporting `800`, `0`, and nothing → the row reads back `800`; no round reporting → the field is empty; read back through the store, not the struct | not summing, or losing presence |
| T8 | `TestMigrateCachedTokens` (store): a pre-change database gains the column, keeps its rows, and is unchanged by a second run | the migration skipped, or run twice |
| T9 | `TestResponsesRequestsShareAPrefix` (providers): two requests laid out as S0 sends them serialize to Responses input items with a shared prefix up to the previous user item | a per-request value in the serialization |
| T10 | conformance `chat.cached-tokens`: registered in `contracts/conformance-scenarios.json` (endpoints, `cli` coverage); a uniquely named loopback provider, cleaned up; `POST /api/chat/send` through the generated client and the SSE decoder; the terminal assistant row matched by ID in `GET /api/chat/messages`; the count asserted in both places | the field unmapped |

`TestQuickChatKindOneSystemMessage` pins today's contract — "the recall inside
it as the context section" — and is rewritten to pin the new one: still one
system message, the role first, the recall in the turn.

## Specification delta

A new capability, `quick-chat-prompt`, in the OpenSpec change
`skills-decision-model`: the system message is stable across sends; recall
rides the person's turn and the stored row keeps the person's text; a kind
without a recall section delivers no recall; a recalled record cannot close
its tag; cache hits the provider reports are recorded on the answer row, with
their presence kept.

## Risks

| | Risk | Answer |
|---|---|---|
| R1 | The recall moves from the system message to the user turn | Its authority drops. Tag escaping, the constant heading and one stable guidance sentence (T4). |
| R2 | The model may take a remembered fact as something the person just said | The heading says otherwise, in the block and in the system message. Watch it in use; if it shows, the heading gains a line. |
| R3 | An operator's kind with the recall input elsewhere, or absent | `Split` handles any position; absent means dropped, as today (T5). |
| R4 | Providers' minimum cacheable prefix | Short chats simply do not hit. No harm; the head is no larger than today. |
| R5 | The previous exchange's suffix is read again on each send | Accepted for this slice; stated exactly above. Judged on live numbers; the follow-up layout is recorded. |
| R6 | No live measurement in this slice | The operator's app runs from another build and a second Codex session is using the checkout; it will not be restarted here. Evidence in S0 is structural (T1–T5, T9) plus the new field (T6–T10). The live before/after is taken at the next restart and recorded under Outcome. |

## Review

Reviewed read-only by `gpt-6.2-sol` through Codex at high reasoning, against
the constitution and the code, before any of this was built. Verdict: *proceed
with changes; the slice is too big with the final-round change in it*. Every
finding is dispositioned here; the plan above already carries the changes.

| # | Finding | Disposition |
|---|---|---|
| 1 | **P1 — Folding preserves less than claimed.** After a tool exchange, the previous user turn's change makes the tool-call message and tool results a miss too. | **Accepted; the claim corrected.** The promise is now the conditional longest-prefix statement above, with the tool-exchange cost named. The layout that keeps the prefix whole is a recorded follow-up. |
| 2 | **P1 — Clearing, the summary, reasoning replay and the Responses adapter can end the prefix earlier.** | **Accepted.** The promise is scoped to the listed unchanged conditions and says where it stops. T9 covers the Responses serialization. |
| 3 | **P1 — Defer the final-round note move.** Retry ordering and staged cards make it its own verification. | **Accepted and taken further: dropped.** A final round offers no tools, and the tools block precedes the messages on the wire — so the round misses before its first message whatever the note does. The requirement and the task are removed. |
| 4 | **P1 — Recalled text can impersonate the current user.** | **Accepted.** Tag escaping, a constant heading, one stable guidance sentence in the system message; T4 plants a closing tag and a fake instruction. |
| 5 | **P1 — Cache accounting loses Responses usage and a reported zero.** | **Accepted.** The third spelling; precedence defined; a reported flag carried through the sum; T6 and T7 cover zero, absence and mixed rounds. |
| 6 | **P1 — The API change was not contract-first, and persisted reads were unverified.** | **Accepted.** The contract leads; `CONTRACT_CHANGE=1` and `task codegen` precede code; the fresh schema, the migration, the insert and every scanner projection are named; T7 reads back through the store, T8 reopens twice. |
| 7 | **P2 — The renderer contract conflated absent and empty inputs.** | **Accepted.** `Split` is one validated pass over one kind and snapshot; T5 covers the alternate tag, the empty and the absent supplier, and the only-section case. |
| 8 | **P2 — T1 and T2 missed request-assembly regressions.** `ModelText()` adds attachment instructions; the same text twice catches the wrong row. | **Accepted.** The prefix is applied to the current row's `ModelText()` by ID; T1 uses duplicate text and an attachment. |
| 9 | **P2 — T8 (the scenario) needs registration.** Registry/manifest parity is enforced. | **Accepted.** Now T10, with registration, a unique loopback provider, the generated client and the SSE decoder, and the row matched by ID. |
| 10 | **P2 — Pin the existing events and the documentation.** | **Accepted.** T2 asserts the transcript events exclude the recall and keep the person's text; the Quick Chat composition docs are updated; `docs:index` and `docs:check` run after the plan and the spec changed. |

## Outcome

Built as planned, on the branch `skills/decision`. What the code does now:

- `sysprompt.Renderer.Split` and `Splitter` (`lib/sysprompt/kinds.go`): one
  validated pass; a `Volatile` render option carries the named inputs'
  sections out of the head. `RecallBody` escapes tags and opens with a constant
  heading; `RecallGuidance` is the one stable sentence (`sysprompt.go`).
- The composer seam returns `chat.ComposedPrompt{System, Turn}`;
  `windowToChatMessagesWithTurn` applies the turn to the current row's
  `ModelText()` by ID, on the request alone; `wireLeanChat` composes through
  `leanPrompt` (`daemon/boot/researchpath.go`).
- `ChatUsage.CachedTokens` with `CachedTokensReported`, three spellings on
  both decoders, `Add` keeping presence; `messages.cached_tokens` with its
  guarded migration, in every projection and the API view; `cached_tokens` in
  the contract and both generated clients; the conformance scenario
  `chat.cached-tokens`, registered and driving a real tool round.

Evidence — every guard earned on its plant, the production code restored
byte for byte after each (`/tmp/s0_plants.py`, 15 of 15), and the conformance
scenario failing through the real binary when the view's mapping is removed:

| Test | Plant it fails on |
|---|---|
| `TestQuickChatHeadIsStableAcrossSends` | the prefix applied to every user row |
| `TestRecallRidesTheTurnNotTheRow` | the composed turn persisted; the recall in a transcript event |
| `TestRoundsExtendTheRequest` | a round mutating an earlier message |
| `TestRecallCannotForgeTheTurn` | the escaping removed |
| `TestLeanPromptGuidesAndStaysStable` | the guidance sentence only when something was recalled |
| `TestSplitOmitsVolatileInputFromHead` | `Split` rendering the input in the head |
| `TestChatUsageReadsCachedTokens` | a spelling dropped; a reported zero losing its presence |
| `TestAnswerRowSumsCachedTokens` | the rounds not summed; the row not written |
| `TestMigrateCachedTokens` | the migration skipped; not guarded |
| `TestResponsesRequestsShareAPrefix` | a wire id that changes with every call |
| `TestChatViewKeepsCachedTokens` | the view's mapping removed |
| conformance `chat.cached-tokens` | the view's mapping removed, through the binary |

Two weaknesses the plants found in the tests themselves, before they found
anything in the code: the fake completer recorded each request's *slice*, and
the rounds of one send share a backing array — so a prefix comparison compared
a thing with itself until the test copied each request as it was made; and the
Responses test first compared only the items that carry no call id.

`task test:conformance` is green with the new scenario; the full
`task verify` result is recorded in the commit that carries this.

**The live measurement** — taken when the operator restarted the app from
this branch, on their configured provider (Z.ai `glm-5.3`), in the default
Quick Chat session: two sends on the old build, then the same two on this one.
Usage is summed over each exchange's rounds, as the field is defined; the old
build recorded no cache count.

| | First frame | Total | Input tokens, summed | Served from the cache |
|---|---|---|---|---|
| old build, send 1 | 1.5 s | 31 s | 34,687 | not recorded |
| old build, send 2 | 1.8 s | 50 s | 88,262 | not recorded |
| this build, send 1 | 2.1 s | 20 s | 59,167 | **43,008** |
| this build, send 2 | 2.1 s | 20 s | 51,237 | **46,336** |

What it shows: the provider reports the cache, and with the head stable most
of what the exchanges read — about three quarters and nine tenths of their
input tokens — was served from it.

What it does **not** show: a faster first frame. Two sends each, on a session
whose history grew by two long answers in between, cannot separate the
change from the noise; the first frame took 2.1 s here against 1.5–1.8 s
before, and the shorter totals came from shorter answers, not from this
slice. The gain S0 can claim from this run is the cache share — input billed
at a fraction — not latency. A latency claim would need many sends of a fixed
length on a fixed history, which is a measurement of its own.
