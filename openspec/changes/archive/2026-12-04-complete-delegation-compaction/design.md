# Design

## Context

Task 6.2 of `goal-execution-optimization` accumulated implementation and findings across `handoff_round.go`, `history_policy.go`, store handoff/source admission, and the kernel compactor. Exact child projections and round checkpoints exist, but successful results can still fall back to compact receipts; matching hooks do not review complete source evidence; generic tool identity and transitive provenance are incomplete. The old task's notes are a historical record, not proof of completion. The worktree also contains an interrupted, unverified edit in `handoff_round.go`; inspect and test it before relying on it.

## Goals / Non-Goals

**Goals:** Complete and verify full handoff, current authorization, replay, and exact context preservation for both engine loops. Make the work deliverable in ordered slices with explicit acceptance tests.

**Non-Goals:** Redesign research intent analysis, model-timeout steering, the source index, or the frontend. Those have separate follow-ups. Do not assume generic tool results are source-free or re-execute tools to recover history.

## Decisions

1. **Finalize per round and bind each occurrence.** Keep exact write-ups and source views occurrence-bound with durable intent checkpoints, parent chains and independent presence markers. Finalize all sibling and nested proofs after the round; pair reused call IDs by occurrence. Reauthorize the exact transitive source/recipient closure at each hook or model boundary. A missing mapping, incomplete checkpoint or ambiguous proof produces an explicit outcome, not a compact-only success. Preserve distinct failed/refused outcomes so a blanket error does not hide legitimate partial work.
2. **Use host-owned tool registrations.** Introduce opaque generation identities at the provider registration/inventory owner, with a lease that pins the collision-winning provider and slot through dispatch and disclosure admission. A provider unable to invalidate its generation on changes is unprovable; process-local identities do not survive restart. A tool's name, self-reported origin, pointer hash, or a later same-name lookup is not identity. Identity proves capability continuity, not source freshness or authorization.
3. **Bind hook dispatch before invoking it.** Assemble the complete approved write-up, relevant source views, input, and immutable hook roster/configuration under source, recipient and registry leases. Release leases before executing arbitrary hooks. A decision must bind to the exact material and hook configuration; admission and replay must reject a changed or absent proof and enforce later policy updates prospectively. Determine the safe representation of a durable decision without storing private child transcripts. A truncated hook payload is not full review.
4. **Preserve rather than infer evidence.** Keep compaction policy in `internal/compaction`. Carry exact protected instructions, structured tool exchanges and authorized evidence into the actual prepared request; avoid citation-format heuristics as proof of completeness. Budget after projection and offered schemas. If it cannot fit, stop with the user-selected larger-context/narrower-task explanation. No compaction or retry may rerun side-effectful tools.
5. **Keep legacy failures honest.** Reauthorize historical occurrences where a durable host-issued proof supports it. Exclude unprovable older MCP or delegated data and report incomplete evidence. Do not invent provenance. Keep compatibility data readable for audit without disclosing it to models or hooks.

## Risks / Trade-offs

- [Provider identity can change between inventory and execution] → bind the winning registration at actual dispatch and recheck under its owner's lease; test collisions, removal, restart and concurrent replacement.
- [Hook configuration or source access changes during hook execution] → freeze an admitted dispatch under leases, invoke outside them, then reauthorize before subsequent disclosure.
- [Completeness checks can suppress legitimate partial results] → model success, fixed refusal, failed child and unavailable proof separately; exercise each in both loops.
- [Protected exact evidence exceeds fixed capture or model limits] → base the limit on actual request budget where possible and report the limit without silent truncation or tool replay.
- [Existing receipt markers can be removed together] → define and test an independently anchored coverage invariant or fail closed; do not claim tamper detection for coordinated deletions without proof.

## Migration Plan

Add versioned local proof records without overwriting user data; older rows without sufficient proof remain unverified. Preserve original audit rows and existing API compatibility. Rollback retains durable data, while older binaries must not interpret new proof as authorization. Contract-first codegen applies if API/event shapes change.
