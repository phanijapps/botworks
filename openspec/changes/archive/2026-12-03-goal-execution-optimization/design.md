# Design

## Context

The current ADK tool node is explicitly sequential; pending tool IDs and per-session host attribution assume that order. Delegated children inherit the parent model unless an agent pin resolves. The engine already provides 12 KiB result offloading, in-run compaction, per-completion usage, lifecycle events, and an approved scoped handoff reader. `recover-research-synthesis` is an in-flight prerequisite for trustworthy blank/partial handoffs and explicit synthesis recovery. The archived ADK decision deferred `intent-contract-v2` plan events and `intent-model-routing`; neither is a separate active change. The archived shared-session-state change deferred its feed-backed handoff transition.

## Goals / Non-Goals

**Goals:** make goal progress and costs observable, improve time to useful evidence and final output, and enforce quality and resource bounds across independently deployable slices.

**Non-Goals:** promise a particular model is universally best, infer factual truth from tool usage, alter user pins or restrictions, bypass post-tool hooks, silently retry side effects, or automatically restart an existing run. The optimization plan is not limited to research.

## Decisions

1. **Measure first.** Define contract-first per-execution phase transitions and snapshots with queued, active, done and unknown states, monotonic in-process duration and persisted wall stamps, model identity/source, completed usage and budgets. Live counts aggregate completed provider responses; estimates are labeled; never sum overlapping spans as wall time. Replay and reconnect deduplicate by event ID. Avoid raw prompts, credentials or source content in telemetry.
2. **Progress-aware work.** Elapsed time is a diagnostic signal, not a default model-call or agent deadline. Preserve explicit user cancellation and limits explicitly requested for a run; retain bounded read-only retrieval attempts and safe retry rules without turning a slow source into a failed agent. Track actual phases, last observed activity and unknown provider progress. At a configurable observation threshold, emit a replayable slow-work signal and queue a concise steering instruction for the next safe model/agent boundary: prioritize unmet acceptance criteria, reuse authorized work, avoid redundant exploration and produce a grounded result with stated gaps. Where an existing host interface supports safe mid-run steering, deliver it through that interface; otherwise show that steering is queued. Do not claim to steer an already-dispatched non-streaming request or infer token progress from elapsed time. Never cancel or replay an ambiguous call, repeat side effects, or silently switch models/providers to force speed. A truly failed provider remains an attributed failure, and explicit user cancellation remains cancellation. Remove the introduced default three-minute cap and its failure messaging, preserving backwards-compatible reading of stored timeout events/configuration and honoring explicit user-requested limits.
3. **Safe parallelism.** Parallelize independent delegation calls only under a bounded scheduler, not all tools by flipping `ExecuteSequentially`. Give each call stable occurrence identity, execution-local attribution and isolated state; queue visibly; preserve input-order fold-back and scope checks. Cancel running and queued children with the parent. Coordinate declared filesystem writes; unknown shell side effects and conflicting outputs remain serialized or require explicit isolation. Audit shared host state, mutable trackers and eventbus ordering with race tests.
4. **Model selection.** Reuse the recorded D7–D9 routing decision: root explicit selected model or ward pin and child agent pin remain authoritative; otherwise host-validated intent assignment by role/task, then existing fallback. Honor the recorded cloud-first preference only when cloud is permitted; explicit local selection and local-only policy cannot be raised to cloud. Validate catalog membership, provider availability, tool capabilities and local/cloud policy; report source and rejected assignment reasons. The analyst and summarizer use their own existing precedence. An unsupported capability is unknown, not assumed. Record actual model at invocation; no speculative claim about provider token costs or performance.
5. **Evidence and completion.** Track explicit user goal requirements, sources and unresolved claims; a host-checked artifact or approved evidence receipt is not itself proof of factual correctness. The agent can request synthesis when evidence is sufficient; the host honors explicitly requested limits and reports gaps. Reuse `recover-research-synthesis` for empty/invalid handoffs and synthesis-only retry. No blind reruns of research, writes or provider calls.
   The operator selected a distinct model to assess relevance and conflicts;
   its verdict and resulting answer remain unverified. The host must use the
   complete authorized evidence set and authoritative criteria, refuse an
   incomplete or truncated packet, and recheck authorization and revisions
   before stopping. A shared admission barrier must prevent new exploration
   and account for in-flight descendants before committing the stop. Assessment
   is bounded, tool-free, observable, charged to the run, and constrained by
   the root's locality. A malformed, unavailable, denied, conflicting, stale,
   or timed-out assessment leaves exploration open and preserves partial work.
   Older MCP and delegated projections remain excluded from recovery unless
   their original capability and current authorization can be established.
   Policy changes are prospective: an admitted request retains its immutable
   endpoint, credentials, and model even if settings change before its bytes
   are sent. New requests use the new policy. Review and synthesis results are
   reauthorized under a short commit barrier; stale results are discarded.
6. **Context and reuse.** Instrument the current offload/reclaim pipeline before tuning it. Apply earlier evidence-aware compaction under the existing kernel policy while retaining exact constraints, citations, authorization and protected recent batches. Use a bounded, session-scoped source index with freshness, provenance, and content hashes; honor hook denial and per-execution authorization on every reuse. Concurrent requests for the same permitted source may share one in-flight read; failures and stale entries are never promoted to verified evidence.
7. **Incremental progress.** Publish provisional evidence and missing requirements as attributed, replayable state; render it separately from the final answer. The host labels verification and completion status, and the UI handles partial, unavailable, failed and cancelled states.
8. **Evaluation.** Capture the current run as an anonymized local baseline and build deterministic fake-model/provider fixtures for three independent tasks, slow/unavailable sources, conflicting writes, duplicate URLs, explicit pins and incomplete evidence. Compare wall time, time to first useful result, per-phase delay, token counts, provider calls, and accepted evidence coverage. Initial performance target: on the controlled three-task fixture, parallel makespan below 60% of serial baseline without evidence, attribution or cancellation regressions. Report real-provider and network results separately; no live calls in unit tests.
9. **Plan and shared-feed continuity.** Implement the deferred intent-contract-v2 goal plan as one authoritative plan with task dependencies, acceptance criteria and attributed lifecycle events; reuse an existing middleware only if it maps to that contract rather than creating a competing vocabulary. Integrate the deferred shared-session-state handoff transition: children publish scoped findings, the parent sees the bounded handoff and authorized shared-feed references, and hooks, privacy and provenance remain in force. The existing handoff envelope and session-history reclaim keep their respective ownership.

## Risks / Trade-offs

- Unsafe concurrent writes or shell side effects → fail closed or serialize unless explicit isolation is available; cover overlapping paths and cancellation.
- Faster completion may omit essential evidence → evaluate accepted evidence and uncertainty alongside speed; partial remains partial.
- Routing or caching can cross a policy boundary → validate pins, permissions, local/cloud settings, freshness and hook decisions on every use.
- Reduced context may discard critical constraints → preserve required task instructions and citations, and fail visibly if a protected batch cannot fit.
- Provider latency and token metering vary → benchmark fake deterministic work separately from optional real-provider measurements; never promise a fixed production speedup.

## Migration Plan

Add contract and client changes before handlers. Ship telemetry and bounded retrieval first, then safe parallelism and routing, then context reuse and incremental outcomes, each with a rollback switch and compatibility tests. Preserve existing event replay and data; recover-research-synthesis owns its already-planned recovery behavior. Do not mutate the current live run.

## Superseding correction: steering and intent continuity

The previously implemented `model_timeout_ms` default and `model_timeout` failure are contrary to the desired behavior and must be removed from the normal execution path in the next implementation slice. Existing historical events remain readable; migration must not silently turn a legacy default into an explicit user limit. A slow non-streaming provider may be uninterruptible without cancelling the request: the system must show waiting and queued steering rather than claim acceleration, completion, or a lack of progress. If a provider reports a real failure, report it truthfully; no speculative retry or side-effect replay. Coordinate with `preserve-research-session-intent` so steering carries the original user goal, constraints, current instruction, completed work and remaining criteria without initiating another intent analysis.

## Compaction decision

When exact user instructions and source evidence cannot all fit in the model context, stop and explain that a larger context or narrower task is needed. Do not silently drop or summarize potentially important material. The existing pattern-based citation retention does not yet enforce this choice for arbitrary evidence or formats; task 6.2 remains open until the implementation and tests do so.


### Exact delegated evidence

The bounded delegation envelope is a Timeline receipt and must not be confused
with the parent model's complete evidence. A child-authored summary can omit
citations even when it fits the envelope. The current `omitted_detail` signal
makes that omission visible, but it does not ensure the model retrieves it and
therefore does not satisfy the exact-context decision. Preserve the full
post-hook-approved write-up and all relevant underlying source material in an
execution-scoped model projection, separate from the bounded Timeline event.
Recheck the transitive source and recipient permissions under the existing
admission lease for each live or replayed model call; an approved delegation
receipt alone is not source authorization. Legacy or generic dependencies
without a provable closure cannot be automatically replayed. Validate original
body boundaries and UTF-8 before projection; never reconstruct a clipped body
from the Timeline receipt. Budget the actual complete request before dispatch,
and stop with the user's selected explanation when it cannot fit. Hook
inspection must cover the entire material the model receives; the current
long-result guard refuses when only a prefix can be reviewed. Retain the
bounded range reader as an explicitly scoped interaction, not as a substitute
for guaranteed delivery of required evidence. This change must update the
older bounded-model-handoff specification when the implementation lands.
