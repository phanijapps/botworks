## Context

`recover-research-synthesis` owns the typed local-overflow outcome and the explicit tool-free synthesis retry. This change owns the single reclaim pass that precedes that guard, the approved-history reader, and the reference-preserving compaction prompt. The existing tool wrapper records raw audit before `PostToolUse`, so an audit row cannot prove what was approved. The delegation range reader already scopes reads by session, execution, and occurrence.

## Goals / Non-Goals

**Goals:** Keep exact approved session history reachable after in-run compaction, preserve original instructions and active tools, and continue without repeating completed research, for ADK parents and children.

**Non-goals:** Raw transcript access, new search or file store, tool-schema narrowing, automatic provider switch, a second recovery loop, restart of interrupted tool calls, new HTTP endpoints, general semantic deduplication, or legacy-loop parity.

## Decisions

1. **Approval before identity.** A reference is issued only after the exact model-visible projection is durably approved. The projection is written **after** `PostToolUse` settles and before the next model call, alongside the already-committed result row. If that write fails, the run stops with a defined paired error for that exchange: the result is present in the audit, the model sees a safe paired error, no reference is issued, and no partial projection is adopted. The same projection governs `get_message_by_id`, summarization input, and follow-up hydration. Denied, redacted-away, and unproven legacy bytes never enter lookup. Lookup runs through the tool hooks; a blocked page mints no reference. Timeline and eventbus outcomes carry attribution and offsets, never page bodies, including through the generic tool path.

2. **Occurrence identity.** A tool input is addressed by its stored intent row plus call slot, and a tool result by its stored result row, never by a reusable provider call ID. Reads return the exact approved argument text and the authorized counterpart's stable ID when one exists. Prior-turn access requires explicit admission; the delegation boundary exposes only the parent-owned approved handoff envelope and leaves the existing full-body reader and its hook boundary intact. Approval views cascade with message deletion, and lookup plus page retrieval resolve in one store operation so a delete-versus-read race cannot return content.

3. **One pass, one placement.** Today `compactionMW` runs before `budgetMW` refreshes inventory and inserts the transient nudge, while `usageMW`'s guard sees the final options. The pass moves to a new `reclaimMW` ordered **after** `budgetMW` and **before** `usageMW**, so it measures the same composed payload the guard will: final `state.ToolInfos`, injected context, and the nudge in place. The nudge is recorded by a stable marker rather than a positional index, so shortening history cannot leave it behind or remove a real user message. The existing `compactionMW` and `mw_reduction` clear path are replaced by this single pass. The compaction target is derived in the guard's units (`CheckRequest`'s byte/3 + headroom) as a fraction of the input limit, clamped below it; reclaim also runs whenever the composed request exceeds a known input limit even if the configured target is higher. The local input limit remains the final guard, not a second pass. The protected unit is the assistant tool-call message plus all of its settled results; if the fixed payload plus that unit cannot fit, the pass stops and the guard reports the typed overflow. Integration tests cover `Generate` and `Stream` with a changed tool inventory between steps.

4. **Preview first, summary second.** Older eligible reply bodies are shortened only when their approved originals remain readable, preserving valid pairs and the newest complete batch. If the composed request then meets the target, no summary runs. Otherwise the selected older span and previous summary are preflighted against the summarizer's own limit and the remaining room in the next request. One prompt call is made with a real output cap; the summarizer reports completion status, and the pass rejects explicit truncation, failure, or unknown completion rather than adopting a possibly partial checkpoint. The rebuilt request is remeasured before atomic adoption. Reread pages stay eligible for the same reduction. **Summarizer seam:** `Completer` returns only text and is shared with intent analysis, so this adds a separate capped, status-bearing `Summarizer` completion method; compaction callers and fakes migrate to it, intent analysis is untouched, and a provider that cannot enforce an output cap reports `unsupported` so the pass declines to summarize rather than guessing.

5. **Notes are data.** Generated notes are inserted as an assistant-role historical block with explicit delimiters, not through the system-message path and never as a user message, for both in-run and follow-up hydration. Placement never orphans an assistant tool call from its results. The engine does not promise that a model is immune to hostile text in history; it enforces policy, authorization, instructions, and mounted tools itself. References are parsed separately from prose and checked against the approved input set; an invented ID is not linked, and a valid ID grants nothing.

5a. **Fidelity pass and provenance.** Before adoption, every number, identifier, and post ID in the generated summary is matched against the approved compaction input's payload and citation metadata, never against prompt text or substrings; unmatched items are stripped and the rebuilt request is remeasured. This is a string check with no model call. Feed-read projections carry provenance, so a followed peer's post bodies that entered through read history are filtered out of the summarizer input, including on hydration; only reauthorized peer post IDs may be cited.

6. **Prompt is editable, enforcement is not.** `compaction.md` is seeded once through the registry in the operator's format and is not mounted in the research system prompt. Only approved older model-facing history and the previous summary are supplied, labeled with stable IDs and roles. The host instruction asks `Critical Context` to keep important facts with their IDs and to say what to verify on reread, preserving conflicting figures rather than reconciling them by omission. The original system instructions, tool definitions, and exact task are unchanged. Default format:

```text
## Goal
[What the user is trying to accomplish]

## Constraints & Preferences
- [Requirements mentioned by user]

## Progress
### Done
- [x] [Completed tasks]

### In Progress
- [ ] [Current work]

### Blocked
- [Issues, if any]

## Key Decisions
- **[Decision]**: [Rationale]

## Next Steps
1. [What should happen next]

## Critical Context
- [Data needed to continue]

<read-files>
path/to/file1.ts
path/to/file2.ts
</read-files>

<modified-files>
path/to/changed.ts
</modified-files>
```

7. **Mount once, gate explicitly.** `get_message_by_id` is registered once through the tool-provider seam and filtered by normal inherited allowlists. Its name is reserved against MCP collisions, and it is excluded from research-evidence checks. No new config switch; compaction cannot grant it. When it is not mounted, compaction issues no references the run cannot read.

8. **Pagination.** Pages are at most 4,096 UTF-8 bytes. End of message is reached when the returned page ends at or before the approved length and no next offset is reported. Offsets that split a rune, exceed the approved length, or overflow are rejected without revealing private metadata.

## Risks / Trade-offs

- A reference existing does not prove source fidelity or that a model will use it. Acceptance requires proving actual pointer use with a fact hidden outside the kept tail, not merely an ID in summary output.
- Byte estimates are not provider token counts; the guard keeps its margin and does not claim wire-exact sizing.
- Subsequent turns can reload older history. The follow-up is a release gate; a durable cut marker is added only if that gate proves it necessary, and no resume support is claimed from an in-run checkpoint.
