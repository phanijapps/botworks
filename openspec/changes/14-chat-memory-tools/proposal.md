# Proposal

> **SHELVED — 2026-12-07, before implementation, by the operator.** The
> finding stands (measured: `error: unknown tool "memory_remember"` in the
> chat session; the persona advertises what the chat roster withholds). The
> fix as written — the root hand-wiring one more tool list into one more
> plane — is the pattern that produced the drift: plugins should advertise
> their capabilities, and every plane's roster and prompt should derive from
> that. Rethinking the gap first; the ACs below are kept as the regression
> the eventual design must satisfy.


## Why

"When I ask it to remember, it isn't" — in Quick Chat, that is exactly what
happens, and the timeline says why. Today at 14:26:27 in the `default`
session the model called `memory_remember` and the daemon answered
**`error: unknown tool "memory_remember"`**. (At 14:23 it tried a garbled
multi-tool name — `memory_recall_all<tool_call>knowledge_about…` — and got
the same answer; that one is the model's output, not the service's.)

The cause is a gap between what the chat model is told and what it is given:

- The persona every chat session carries includes the **Tools** section
  (`chat-modes`: "Chat sessions carry the persona + Context … the SAME voice
  and identity"), and that section advertises the alaya tools —
  `memory_remember`, `memory_recall`, `memory_revise`, `memory_history`,
  the knowledge tools (`seedassets/prompts/tools.md`).
- The **research** plane offers them: `daemon/boot/boot.go` merges
  `alayaSys.ToolProvider(...)` into the engine's tool plane.
- The **chat** plane does not: `wireChatToolPlane` (`daemon/boot/chatplane.go`)
  gives the lean exchange the ward tools and the MCP tools — and nothing
  from alaya. Recall is injected into the prompt (`wireLeanChat`), so chat
  *knows*; it cannot *remember*.

So the memory piece is mounted (the operator is right), the prompt promises
it, and the chat roster withholds it. The spec's "nothing more" was written
about the research pipeline (Task Analysis, Skills, Active Ward), not about
the memory tools the persona already names.

Not in scope, recorded: the distiller reports "9 dead-lettered" sessions
(marked after repeated failures, most likely from the days the embedding
runtime was off); whether to reset those markers and retry is a separate
decision. The garbled tool name is the model's; the service's answer was
correct.

## What Changes

1. **Chat sessions offer the memory tools.** `wireChatToolPlane` takes the
   memory system and appends the same alaya tool provider the research plane
   uses (`Source: agent`, `AgentID: "chat"`), through the same host-context
   stamping — memory written from chat is attributed to chat.
2. **The promise and the roster are held together by a test**: a `daemon/boot`
   test asserts that every alaya tool the persona's Tools section names is
   offered to the chat exchange — the exact inconsistency that produced
   "unknown tool" fails the suite from now on.
3. **The spec says so**: `chat-modes` MODIFIED — chat sessions carry the
   persona, the Context section and the memory tools; research adds the
   pipeline. A scenario: asking the chat to remember stores the record.

## Impact

- `daemon/boot/chatplane.go` (+ its wiring call in `boot.go`), a test in
  `daemon/boot`, the `chat-modes` delta, `daemon/chat/AGENTS.md` or
  `daemon/boot/AGENTS.md` noting the chat plane's roster. No contract change
  (the tool calls flow through the existing chat tool-call protocol). No UI
  change: the Work panel already renders `memory_remember` steps.
