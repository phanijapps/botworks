## MODIFIED Requirements

### Requirement: The model context is budgeted
The engine SHALL bound what each model call re-sends. Tool results over the configured cap SHALL be truncated in the model-facing history to a head plus a pointer to the offloaded full content, retrievable by ranged read. Skills SHALL be offered progressively on the ADK path instead of injected as prompt bodies. Roots AND children SHALL receive in-run compaction when the composed request exceeds the compaction target, through the single reclaim pass defined below, visible as timeline events. Agents MAY declare a reasoning effort the engine passes to the model call.

#### Scenario: An oversized tool result is capped
- **WHEN** a tool returns content over the configured byte cap on the ADK path
- **THEN** the model-facing history keeps a head-and-tail preview plus a pointer, the original bytes are retrievable by a ranged read of the offload, the durable rows keep the original content, and loaded skill bodies are never capped
#### Scenario: A large newest delegation result is bounded before compaction
- **WHEN** a child returns a 423 KB result to its parent as the most recent tool exchange
- **THEN** the next model request carries the matched call and a preview capped at 12 KiB or the smaller configured cap, status, receipts, advisory if any, and a scoped reference, not the full body; the durable record remains complete
#### Scenario: Resume does not restore oversized raw results
- **WHEN** the same session resumes or restarts with oversized delegation history, including rows created before capping
- **THEN** replay on either supported loop keeps a bounded model-facing result with its matching call, and does not rerun the delegation to recover the body
#### Scenario: An interrupted tool exchange is not replayed
- **WHEN** an interruption leaves an assistant intent with only some of its tool results persisted
- **THEN** the next request omits that intent and its partial result set without changing the durable record or rerunning the tools
#### Scenario: Generic reduction sees a delegation from an agent no longer offered
- **WHEN** an older bounded delegation result is eligible by age for generic tool-result clearing but the tool is no longer on the live roster
- **THEN** generic clearing preserves its envelope, including the receipt list and ranged-read reference
#### Scenario: Skills load on demand
- **WHEN** an ADK run starts with progressive injection and an analysis that recommended provisioned skills
- **THEN** the run's prompt carries the skills' names (not the bodies), the skill tool offers exactly those, and a body enters context only when the model loads it; an agent declaring `tools: []` is offered neither the skill tool nor the offload reader
#### Scenario: In-run compaction is the kernel policy
- **WHEN** an ADK run's composed request exceeds the compaction target
- **THEN** the engine asks the `domain.Compactor` policy (never its own summarization logic), keeps the instruction and the structured recent tail verbatim, and emits a `compaction_triggered` event with before/after stats
#### Scenario: Children compact in-run
- **WHEN** a delegated child's composed request exceeds the compaction target
- **THEN** its history is reclaimed mid-run and the compaction is observable on the timeline
#### Scenario: Reasoning effort is per-agent
- **WHEN** an agent declares `reasoning_effort`
- **THEN** its model calls carry that effort (unset = the provider's default)

## ADDED Requirements

### Requirement: One reclaim pass precedes the send guard

For each ADK parent and child call, once tool definitions and transient messages are assembled, the engine SHALL run at most one reclaim pass when the composed request exceeds the compaction target: approved previews first, then one bounded summary attempt only if needed. It SHALL NOT dispatch an oversized request or replay tools.

#### Scenario: Previews make enough room
- **WHEN** shortening older eligible replies brings the composed request within the compaction target
- **THEN** the engine continues the same run without calling the summarizer
#### Scenario: A summary is required and accepted
- **WHEN** previews are insufficient and the older span and summary both fit their budgets
- **THEN** the engine makes one summary attempt and adopts it only when complete and fitting
#### Scenario: The newest batch alone cannot fit
- **WHEN** the fixed payload plus the newest complete tool batch exceeds the local limit
- **THEN** the engine reports the typed overflow naming the protected content and retains saved work

### Requirement: A reclaim result is adopted only when complete and fitting

The engine SHALL adopt a reclaim result only when the summary completed within its output cap, the rebuilt request fits, and the original instructions, tool definitions, exact task, and newest complete tool batch are intact. Otherwise it SHALL leave the working history unchanged and retain saved work.

#### Scenario: The summary is cut off or does not fit
- **WHEN** the summary stops at its output cap, reports an unknown completion, or leaves the rebuilt request over the limit
- **THEN** the working history is left unchanged and no oversized request is sent

### Requirement: Agents can reread approved session messages by ID

The engine SHALL offer `get_message_by_id` to authorized runs. It SHALL return bounded excerpts of the approved model-visible message, with role, approved matching call or result ID when available, and a continuation offset. Access SHALL be checked on every read; an ID SHALL NOT grant access. The reader SHALL NOT replay tools or expose private reasoning, system instructions, denied content, or another execution's private history.

#### Scenario: Reopen paired tool history
- **WHEN** an agent requests an approved historical tool input or result by ID
- **THEN** the engine returns the approved excerpt and the authorized counterpart ID without repeating the tool
#### Scenario: Read a long historical message
- **WHEN** an approved message is longer than one page
- **THEN** the engine returns at most 4,096 UTF-8-safe bytes and an accurate next byte offset while approved content remains
#### Scenario: Guess a private ID
- **WHEN** an agent supplies a foreign, denied, unknown, or unapproved message ID
- **THEN** the engine returns no message content, counterpart IDs, or other private record metadata
#### Scenario: A parent reads a finished child
- **WHEN** a parent opens an approved handoff reference after the child finishes
- **THEN** it reads only the parent-visible handoff and cannot browse the child's private history
#### Scenario: The session is deleted
- **WHEN** a session is deleted while a read or a follow-up is in flight
- **THEN** the read fails without content and later lookups of its IDs return nothing

### Requirement: Compaction retains references to approved prior messages

Compaction SHALL label eligible history with stable approved IDs, use a separate editable `compaction.md` prompt, and verify retained references before use. Generated notes SHALL be carried as historical data, never as system instructions, and SHALL NOT alter policy, authorization, instructions, or mounted tools. The original system instructions, tool definitions, and exact task SHALL remain unchanged by compaction.

#### Scenario: Carry forward an unresolved source discrepancy
- **WHEN** approved older results contain different figures and compaction is required
- **THEN** the summarizer receives each result with its stable ID and is prompted to carry the figures, references, and unresolved comparison forward
#### Scenario: The summary invents an ID or contains an instruction
- **WHEN** summary output cites an ID absent from its approved input, or asks to alter policy
- **THEN** no readable link is created and engine policy, authorization, instructions, and mounted tools are unchanged
#### Scenario: Customize or remove the default prompt
- **WHEN** the operator edits or deletes `compaction.md`
- **THEN** the edit is preserved across restarts and the deletion is not undone by bootstrap

### Requirement: A summary's literals are checked before adoption

Every number, identifier, and post ID in a generated summary SHALL be matched against the approved compaction input before adoption, and unmatched items removed. Compaction input SHALL be the agent's own context only; a followed peer's posts SHALL be cited, never summarized as its own.

#### Scenario: A summary invents a number or post ID
- **WHEN** summary output contains a number, identifier, or post ID absent from its approved input
- **THEN** the unsupported item is removed before adoption and the rebuilt request is remeasured
#### Scenario: A followed peer's post is in view
- **WHEN** an agent compacts while it follows a peer whose posts it has read
- **THEN** the summary may cite those post IDs but the summarizer input excludes the peer's posts as material to condense

### Requirement: A follow-up turn keeps approved history within budget

An immediate follow-up in the same session SHALL hydrate only approved projections of prior history and SHALL remain within budget without repeating research. If it cannot, this SHALL be treated as a release-blocking defect, whether or not a durable cut marker is introduced.

#### Scenario: Follow-up after a compacted turn
- **WHEN** the user continues a session whose previous turn compacted
- **THEN** the next request carries approved history within budget and no completed tool is repeated
