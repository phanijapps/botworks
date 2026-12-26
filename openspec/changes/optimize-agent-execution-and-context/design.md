---
id: openspec.changes.optimize-agent-execution-and-context.design
title: Agent performance design
type: change
area: openspec
status: active
summary: Measure a complete task, bound repeated context and preserve safe execution and delivery.
tags: [openspec, chat]
updated: 2026-12-25
---
# Design

## Context

The [proposal](proposal.md) uses December 15–25 historical agent traces. Median generation count was five rounds. One 116-second turn spent 2.24 seconds in 13 shell calls across nine rounds. Separately, the shell p95 was 168.5 seconds. Timings around a model call include transport and persistence. No retained default Quick Chat transcript was available for an equivalent timing baseline. The two-fragment browser test established incremental rendering only.

## Goals / Non-Goals

Measure latency to the first usable answer and completion, reduce cumulative work, and protect task correctness after restart. Preserve the [product guarantees](../../../docs/product/product.md), including local storage and complete skill loads. No layout or styling changes, external benchmarks, shared persistent shells, autonomous provider changes or changes to permission scope.

## Decisions

### S01 and S12 — Compare complete tasks

Start with local test observers and existing diagnostics. Use monotonic intervals within one process, opaque turn and execution correlation across processes, and bounded aggregation. Session IDs alone cannot identify a turn. Separate admission and lock wait, history, recall, skill ranking, prompt construction, provider dispatch, first reasoning signal, first public answer fragment, tool preparation, process start, wait, output handling, persistence and terminal delivery. Report unsupported phases as unavailable. Record failure class without raw error text. Preserve the existing eventbus obligations. Keep the baseline independent of a public API change.

Measure end-to-end wall time separately from overlapping phases. Report model rounds, tool counts, retries, bytes, estimated context, reported input, output and cached tokens, and allocations. Sum generation costs including summaries and failed attempts where known. Preserve missing counters. Use the same scripted responses or state-dependent fake provider, tool fixtures, model limits, seed, cache state and machine on both revisions. Record commit, commands, environment, sample count, warmup and outcomes. Use virtual time for waits in correctness tests, separate repeated wall-clock runs for latency and allocation benchmarks, and report p50/p95 with sample counts. Use at least 30 measured runs for timing comparisons. Keep timing noise out of deterministic unit assertions.

The historical targets of 40–60% less elapsed time and 50–75% fewer input tokens are hypotheses for matched expensive tasks. Report results by scenario, including misses. An early failure, a missing fact or a dropped tool cannot count as an improvement. Scripted provider times cannot demonstrate live inference or cache gains.

### S02–S06 — Separate retrieval, working context and durable history

Engine.history currently replays through the goal, filters execution rows, then takes a 400-row tail with a user boundary when trimmed. Fetch the equivalent scoped suffix using a lookback row to distinguish an exact fit from truncation. Preserve existing short-history behavior. Quick Chat uses a 200-row HistoryWindow with summary markers and separate semantics.

The existing clearing policy starts at 50% of input capacity, aims for 30%, keeps four recent tool results and protects unread results. Test earlier clearing at 16K and 32K working budgets for chat and agents respectively. Evaluate larger workloads at 64K. Keep model-specific policies, the conservative input guard and independent estimates intact. Never reserve output twice. Reuse one measured request shape only while messages, tool definitions and framing remain unchanged.

Reduce eligible read tool bodies first, retaining diagnostic excerpts and existing scoped references. The shell already clips by line, byte and line count with head/tail excerpts. Preserve its capture ceiling, hook decisions and truthful persistence failures. Do not truncate a skill that must arrive whole.

If that leaves excess context, reuse existing summary markers and source sequence bounds. Keep trusted instructions, active constraints and corrections verbatim. Bound any optional summary cost and scope to the authorized provider. A summary is reference data. Validate the source boundary before atomic publication and retain the last valid window on cancellation, failure or conflict. If product rules prohibit a proposed replacement, keep the current representation and document the decision before enabling it.

Keep stable definitions deterministic. Preserve replay and provider-specific ordering. Never persist recalled facts to improve cache hits. Prefer request-local preparation over shared caching unless measured benefits justify invalidation complexity.

### S07–S09 — Reduce wasted execution

Use bounded per-execution comparisons of outcomes, attempts and evidence changes, without retaining raw sensitive data in diagnostics. Distinguish recovery, legitimate polling and steering from stalls. Try corrective guidance before an explicit stalled outcome. Avoid a lower universal round cap.

Trace resolveBash through the inner capability and ShellTool.Exec. The outer timer includes more than process launch. Measure actual commands separately from controlled no-ops. Keep platform environment scrubbing, bridge identity, process cleanup and the existing 120-second default and 300-second maximum timeout semantics. Reduce unnecessary polling in agent guidance and use existing job mechanisms where available.

Allow concurrency only within a contiguous group of trusted independent reads. Begin with a small bounded worker count. Reserve shared budgets safely and preserve hooks and authorization for each call. Reassemble by original ordinal. Fall back to sequential dispatch wherever dependencies, stateful hooks or ordering are uncertain.

### S10–S11 — Make delivery safe

Measure the full-exchange Quick Chat mutex before narrowing its scope. Protect clear epochs and same-session ordering. The direct stream already passes fragments through immediately. The 100ms coalescer serves the eventbus. Reconcile ambiguous acceptance before retry, including the ordinary chat fallback.

Research currently drains RunGoal before replay. Some adapters may wrap a completed Generate result. Test genuine streaming with a provider blocked on a release signal. Keep provisional output scoped to the active turn, buffer ambiguous tool or structured content, and finalize from authoritative rows. Cancel and release readers on disconnect according to existing run ownership. Support older clients and completion-only providers. Design any new public fields or events in OpenAPI first and regenerate before handlers.

### S10A — Bound work across an ordinary Quick Chat turn

S10 shortened preparation. A separate failure mode occurs when a recall question triggers skill loading, broad memory retrieval, shell exploration and fresh searches. The motivating pre-S10 trace used eight provider requests and nine tools. Its 83,855 prompt tokens accumulated across requests despite a 16K working target. Reproduce the shape with fictional evidence and a state-dependent fake provider. Capture a fresh S10 baseline, including an extra tool request during finalization.

Start from the turn-scoped reference data in daemon/boot/researchpath.go. Rank and bound relevant facts by bytes or estimated tokens, keeping source dates, corrections and provenance. An offered skill is optional. Use the explicit request, conversation context and evidence coverage to distinguish recall from a request to verify current developments. No extra classifier call, single-word switch or global tool ban. A dated local answer can offer a fresh check. Never claim a live check without evidence. Preserve explicit picks, attachments, agent routing, authorization and locality.

In daemon/chat/chat.go account for each dispatch once, including retry and final-answer paths. Track cumulative input and generated tokens separately from the working window. Use reported usage when available and clearly marked conservative estimates otherwise. Include cached input once. Before optional expansion compare spent plus projected next work and final-answer reserve with a tested soft allowance. Document the chosen thresholds and fallback. Reserve at most one tool-free synthesis after the budget decision. If the model still requests tools or safe synthesis cannot fit, finish explicitly incomplete. Keep hard limits and S07 protections. Emit bounded decisions through existing observability without storing retrieved text.

### S10B — Align the time and token scopes

Quick Chat reuses a root execution. The store adds exchange usage to that root, and ClearSession removes messages while retaining its counters. ContextPanel currently pairs the latest duration with that accumulated usage. Preserve historical counters and derive authoritative values independently of transcript pagination.

| Existing panel label | Scope |
| --- | --- |
| Last response | One completed Quick Chat exchange, all provider rounds counted once, with its own elapsed time |
| Current conversation | Known usage since the last successful clear for this Quick Chat session |
| Historical usage | Cumulative Quick Chat usage for this session, including the current conversation and earlier cleared turns |

Prefer existing complete server values. If needed add compatible optional fields through contracts/openapi.yaml and task codegen first. Never infer a turn by subtracting paginated messages or summing overlapping execution and answer counters. Cache reads are a subset of input. Distinguish missing or partial usage from zero. For failed or cancelled attempts retain known usage in the appropriate totals and keep the last completed response separate. A rejected clear changes nothing. A successful clear resets the conversation boundary atomically and keeps only aggregate history from cleared turns. Retain existing protections against stale responses. For legacy data with unknown boundaries or older daemons show unavailable values rather than inventing a split. No destructive backfill, new navigation or changes to agent-session totals.

## Risks / Trade-offs

- Excessive compression can increase repeated calls. Compare cumulative tokens, critical facts and required actions together.
- Parallel work can increase summed durations. Compare wall time and test under the race detector.
- Earlier delivery can expose content later withheld. Buffer until eligibility is clear and test error and cancellation paths.
- Roll back by slice using the prior policy, ordered execution or completion-only delivery. Keep old transcript rows readable and any added records backward-compatible. Never require deletion of conversation data to roll back.
