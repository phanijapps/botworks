## Why

A smaller request is not a successful compaction if the agent loses the exact instruction or result it needs next. In a two-model synthetic probe shaped from local research runs, fitting more requests did not recover complete answers when previews concealed important facts. Keep approved session history readable after it leaves active context rather than expecting a prompt to preserve every detail.

## What Changes

- Add the model-facing `get_message_by_id` tool for bounded reads of **approved model-visible** session history, including the original user wording and paired tool input and output. Save the exact approved view before advertising a reference; an ID is never authorization.
- Label the history the compactor may read with those stable IDs. Seed the operator's editable `compaction.md` format once, without replacing a user file. Generated notes are historical data, not instructions or permission; references are usable only when host-verified.
- Specify **one** per-request reclaim pass for the ADK parent and child loops, placed after tool definitions and transient messages are assembled and before the send guard. Reclaim previews first, skip a summary when previews make enough room, and otherwise make one bounded summary attempt with a real output cap and completion status, then verify every number, identifier, and post ID against the approved input before adoption. Preserve the original system prompt, tool definitions, exact task, newest complete tool batch and the saved audit.
- Define each agent's post-compaction context, including an orchestrator handling the whole goal: system prompt and tools verbatim, exact tasks, a bounded shared-feed excerpt, a bounded excerpt of the agent's own feed, its own summary citing post IDs, and the newest complete tool batch. Compaction input is always the agent's own context; a followed peer's posts are cited, never summarized as its own.
- Make the immediate follow-up turn a release gate: it must hydrate only approved projections, stay within budget, and not repeat research.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `agent-engine`: Amend the existing model-context budget requirement with the single reclaim pass, approved-message reads by ID, reference-preserving compaction, and follow-up hydration.
- `config-plane`: Seed `compaction.md` once on fresh and marked homes while preserving edits and deliberate deletion.

## Impact

Companion to `recover-research-synthesis` and built on `shared-session-state`: this change **owns** the single reclaim pass and its placement; the post store supplies the stable IDs that summaries cite. That change keeps the explicit tool-free synthesis retry and its contract-first work. The synthesis retry excludes both `get_message_by_id` and the delegation range reader, and binds its evidence packet to the selected failed execution. Reuses the bounded delegation reader's approval rules and existing local stores; no public HTTP or SSE shape change from this change, no new filesystem store, global message search, model switch, second recovery loop, or legacy-loop parity claim.
