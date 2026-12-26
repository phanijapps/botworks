---
id: openspec.changes.optimize-agent-execution-and-context.tasks
title: Agent performance implementation slices
type: change
area: openspec
status: active
summary: Fourteen independently scoped delivery prompts, dependencies and verification checks for the next implementation sessions.
tags: [openspec, chat]
updated: 2026-12-25
---
# Tasks

## Session prompt

For the next batch, use the prompt below. For later sessions substitute the assigned slice once its dependencies are complete.

```text
Implement S10A and S10B only, in order, from openspec/changes/optimize-agent-execution-and-context using the OpenSpec apply workflow. Read AGENTS.md, scoped instructions, proposal.md, design.md, tasks.md and the linked requirements. Treat the two assigned groups below as your implementation prompts. Honor its dependencies and shared verification rules. Use synthetic local fixtures. Keep UI styling unchanged. Preserve completed S01–S10 work. Stop before S11. Report files, measurements, checks, review findings, unresolved risks and readiness for the next slice. Do not commit, push or archive.
```

## Shared verification for every slice

Work from the repository root. Engine file names below are relative to engines/einohand unless qualified. Follow [design decisions](design.md) and [verification](../../../docs/testing/verification.md). Update product documentation when behavior changes. For any HTTP or SSE change edit contracts/openapi.yaml first, run `task codegen`, then implement and check drift. Keep the eventbus observable and tests offline.

Run affected standalone suites (`task test:zh`, `task test:shards`, `task test:engines`, `task test:daemon`, `task test:agent-jk`), both `task test:conformance` and `task test:conformance:product` for behavior, and `task check:frontend` plus `task test:frontend` for client changes. Run `task lint`, `task docs:check` and `task verify`. Request read-only zbot-reviewer review, resolve P0/P1 and address or record P2. Record blocked checks honestly. Mark only verified work complete.

## 1. S01 — Comparable phase measurements

Dependencies — None · [Acceptance scenarios](specs/turn-performance/spec.md)

- [x] 1.1 Trace daemon/chat/{chat,seams,exchange_request}.go, daemon/boot/researchpath.go, engines/einohand/{goal_driver,run_records}.go and agent-jk/wardtools/shell.go. Capture an uninstrumented reference with synthetic fixtures and a throwaway home.
- [x] 1.2 Add bounded phase observations and usage accounting per design. Include overlapping sessions, secret markers, absent counters and interrupted spans. Preserve model requests, event order and tool behavior.
- [x] 1.3 Publish reproducible commands and baseline data for plain chat, no-tool agent, one and many tools, large output, long history, loop, slow command, cancellation and provider failure. Compare observers enabled and disabled. No optimization in S01.

## 2. S02 — Bounded eligible history

Dependencies — S01 · [Acceptance scenarios](specs/working-context/spec.md)

- [x] 2.1 Compare Engine.history with lib/store/{store,window}.go and inspect query plans before adding any index.
- [x] 2.2 Bound execution-scoped reads before the active goal. Differential-test empty, short, exact-tail, over-tail, missing user boundary, interleaved child and error cases.
- [x] 2.3 Benchmark 100, 1,000 and 10,000 rows. Show bounded row materialization, allocations and equivalent history. Leave budget policy unchanged.

## 3. S03 — Working budget and hard guard

Dependencies — S01, S02 · [Acceptance scenarios](specs/working-context/spec.md)

- [x] 3.1 Extend lib/compaction/{policy,clearing,request_budget}.go and compaction/policy.go through existing policy selection on both paths.
- [x] 3.2 Test 16K, 32K and 64K candidate budgets against the current policy. Preserve unread evidence, protected inputs, estimates and guard behavior at exact boundaries and unknown limits.
- [x] 3.3 Show lower eligible context on oversized fixtures, identical short requests and accurate before/after compaction events. Defer semantic summaries.

## 4. S04 — Bounded historical tool evidence

Dependencies — S03 · [Acceptance scenarios](specs/working-context/spec.md)

- [x] 4.1 Trace wardtools/shell_output.go, capability_dispatch.go and run_records.go. Separate model-visible historical excerpts from durable evidence and hook review.
- [x] 4.2 Test 10KB, 100KB and 1MB logs, malformed JSON, Unicode, failures, unavailable references and changed output. Preserve whole-load rules and truthful notices.
- [x] 4.3 Compare cumulative input over repeated rounds against S03. Require unchanged small output, accessible authorized evidence and zero extra compression calls.

## 5. S05 — Durable continuity

Dependencies — S03, S04 · [Acceptance scenarios](specs/working-context/spec.md)

- [x] 5.1 Extend existing history windows and compaction markers with execution-scoped continuity only where policy permits. Track source boundaries and authorized evidence.
- [x] 5.2 Exercise stale updates, restart, old constraints, later corrections, malicious tool text, cancellation, failure and unchanged coverage. Confirm original rows remain intact.
- [x] 5.3 Measure net savings including summary costs and retries. Reject any variant that loses required facts or repeats work on unchanged history.

## 6. S06 — Stable provider prefixes

Dependencies — S03 · [Acceptance scenarios](specs/working-context/spec.md)

- [x] 6.1 Compare daemon/chat/stable_prompt_test.go, exchange_request.go, model_requests.go and provider replay adapters across adjacent turns.
- [x] 6.2 Stabilize eligible prefixes and test invalidation on model, permission, skill, agent, tool and locality changes. Preserve reference-data placement.
- [x] 6.3 Report common prefix bytes and preparation overhead. Separate cache reports from estimates and verify unavailable counters remain unknown.

## 7. S07 — Progress-aware retries

Dependencies — S01 · [Acceptance scenarios](specs/tool-execution-efficiency/spec.md)

- [x] 7.1 Add bounded per-execution progress decisions to goal_driver.go and daemon/chat/chat.go. Preserve hard limits and side-effect protections.
- [x] 7.2 Test repeated refusals, alternating failures, changing reads, legitimate polling, steering and separate delegates. Emit observable recovery and stop decisions.
- [x] 7.3 Prove fewer rounds in stalled fixtures and unchanged successful outcomes for valid multi-step tasks.

## 8. S08 — Shell waits and cleanup

Dependencies — S01 · [Acceptance scenarios](specs/tool-execution-efficiency/spec.md)

- [x] 8.1 Measure goal_bash.go, wardtools/shell.go and shell_routes.go with no-op, reads, output-heavy work, waits and process cancellation.
- [x] 8.2 Optimize only measured setup or polling costs. Verify bridge identity, environment, timeout, child cleanup, output limits and native Bash, PowerShell and WSL compatibility.
- [x] 8.3 Compare short-command latency and long-wait attribution. Document unavailable native runs. Preserve intentional waits and arbitrary command text.

## 9. S09 — Independent tool execution

Dependencies — S07, S08 · [Acceptance scenarios](specs/tool-execution-efficiency/spec.md)

- [x] 9.1 Define trusted eligibility and ordered fallback for both dispatch loops. Treat writes, unknown tools, stateful controls and arbitrary shells as barriers.
- [x] 9.2 Race-test reverse completion, partial failure, denial, cancellation, budget exhaustion, mixed batches and separate sessions.
- [x] 9.3 Compare four independent 200ms fake reads with serial dispatch. Prove overlap with synchronization and show wall-time improvement with identical ordered outcomes.

## 10. S10 — Quick Chat admission and recovery

Dependencies — S03, S06 · [Acceptance scenarios](specs/response-delivery/spec.md)

- [x] 10.1 Measure sendMu, request composition, optional ranking and recall. Improve measured preparation costs without extra classification or capability loss.
- [x] 10.2 Test clear races, concurrent sends, attachments, required recall, skill picks, agent commands and Chat.svelte stream interruption after acceptance. Reconcile before resubmission.
- [x] 10.3 Report local preparation p95 against a 300ms ordinary-fixture target excluding provider time. Confirm direct delivery and exactly one accepted exchange.

## 10A. S10A — Memory-first Quick Chat and cumulative turn budgets

Dependencies — S03, S07, S10 · [Acceptance scenarios](specs/response-delivery/spec.md)

- [x] 10A.1 Baseline the S10 paths in daemon/boot/turn_benchmark_test.go and daemon/chat with synthetic dated evidence, a suggested search skill and a provider that requests additional tools. Contrast recall, stale evidence, missing recall, explicit fresh research and selected skills.
- [x] 10A.2 Bound relevant recall, defer optional skill loading and stop when evidence suffices. Account for all rounds and retries, reserve synthesis, enforce the terminal decision and test omitted usage, repeated final tool requests, steering, cancellation and S10 recovery.
- [x] 10A.3 Verify correct dated recall in one or two calls without fresh research. Compare matched cumulative tokens, elapsed time, rounds, tool counts and factual outcomes. Document thresholds, observable decisions and fallback. Preserve explicit research and existing whole-skill semantics.

## 10B. S10B — Last response, conversation and historical usage

Dependencies — S01, S10 · Run after S10A for combined checks · [Acceptance scenarios](specs/turn-performance/spec.md)

- [x] 10B.1 Trace daemon/chat/final_round.go, lib/store/{chat_execution,local_policy}.go and agent-jk/ui/src/app/ContextPanel.svelte. Identify authoritative usage, duration and clear boundaries. Specify any missing fields in OpenAPI and regenerate before implementation.
- [x] 10B.2 Implement session-scoped accounting and explicit accessible labels in the existing Quick Chat panel. Preserve history, handle unavailable or partial counters, and separate cached input. Test failure, clear races, later sends, pagination, isolation, legacy fallback and restart.
- [x] 10B.3 Prove the exact arithmetic in the acceptance fixture through store, generated-client conformance and Playwright. Verify that reconnect never double-counts, timing belongs to the displayed answer and Agent Sessions stay unchanged. Update guidance and verify both slices together.

## 11. S11 — Progressive agent answers

Dependencies — S01 · [Acceptance scenarios](specs/response-delivery/spec.md)

- [x] 11.1 Trace goal_driver.go, budget.go, responses_model.go, researchpath.go and chat_handlers.go. Specify any public delta contract and regenerate before changing producers or consumers.
- [x] 11.2 Implement eligible progressive answers with bounded event delivery, ordered tool assembly, authoritative reconciliation and completion-only fallback. Retain the current visual design.
- [x] 11.3 Gate a fake provider after fragment one. Assert browser delivery before release. Test malformed calls, disconnect, reconnect, cancellation, late events, structured output and no duplicate final rows.

## 12. S12 — Comparable release evidence

Dependencies — S01–S10, S10A, S10B and S11 · [Acceptance scenarios](specs/turn-performance/spec.md)

- [x] 12.1 Repeat matched S01 benchmarks with scoped recall, fresh research, cumulative budget exhaustion, post-clear usage, memory, delegation, attachments, compacted restart, concurrency, fallback and interrupted streaming cases added. Preserve independent outcomes per workload.
- [x] 12.2 Check combined effects on facts, accepted actions, repeated tools, isolation, cancellation, input totals, cache accounting, resource use and answer delivery. Fix integration regressions only.
- [x] 12.3 Publish commands, revisions, per-workload absolute and relative results, missed targets, limitations and rollback steps. Complete review and verification. Leave archival separate.
