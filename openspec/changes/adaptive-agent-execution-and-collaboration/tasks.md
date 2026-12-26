---
id: openspec.changes.adaptive-agent-execution-and-collaboration.tasks
title: Adaptive execution delivery checklist
type: change
area: openspec
status: active
summary: Five slices and a session handoff for scoped evidence, reliable commands and managed local jobs.
tags: [openspec, chat]
updated: 2026-12-25
---
# Tasks

## Session handoff

```text
Use OpenSpec apply. First verify optimize-agent-execution-and-context. Inspect its working tree, S12 tests and release-results.md before relying on checked boxes. Preserve all existing edits. Finish outstanding verification, review and documentation, including unresolved browser failures. Record any independently reproduced baseline failures honestly. Keep archival separate.

Then implement adaptive-agent-execution-and-collaboration in delivery order A04, A03, A19, A09, A10. Read AGENTS.md, scoped instructions, proposal, design, specs and tasks. Start from measured S12 controls. Follow the verification rules below, check off only verified work and continue through the five slices without routine confirmation. If blocked, finish independent work and identify the dependency. Stop before the 15 backlog slices. Report measurements, tests, review findings and limitations. Do not commit, push, archive or restart the user's app.
```

## Verification for each slice

Use [design decisions](design.md) and [repository verification](../../../docs/testing/verification.md). Run synthetic fixtures offline in disposable homes. Preserve unrelated changes. Record baseline and after measurements, correctness, limitations and rollback in a change note. Update applicable product and architecture guidance. Use existing module boundaries, eventbus and generated clients. Public HTTP or SSE changes start in contracts/openapi.yaml followed by `task codegen` before implementation. Check generation drift.

Run applicable standalone race suites, both conformance targets and any affected client checks. Ensure the product includes the UI for product conformance. Run `task lint`, `task docs:check`, `task verify` and strict OpenSpec validation. Obtain read-only zbot-reviewer review, fix P0/P1 findings and fix or record P2. Recheck after fixes. Do not accept silent data loss, missing evidence or skipped operations as performance improvements.

## 1. A04 — Task-relevant context

Requires S12 baseline · [Acceptance](specs/agent-evidence-selection/spec.md)

- [x] 1.1 Reproduce history and chat_history from daemon/boot/turn_benchmark_test.go alongside the S12 controls in daemon/boot/release_benchmark_test.go. Add a narrow follow-up with a dated correction, unrelated tool bodies and a multi-topic control. Mark protected data before measuring.
- [x] 1.2 Implement deterministic request-only selection using existing windows, complete exchanges and policy guards. Trace reductions through compaction events without recording private content. Preserve ambiguous follow-ups and original durable rows.
- [x] 1.3 Differential-test short prompts, steering, child isolation, attachments, replay and restart. Compare cumulative input, rounds, facts and latency with S12. Explain any protected fixture that cannot shrink.

## 2. A03 — Shared memory preparation

Integrate with A04 · [Acceptance](specs/agent-evidence-selection/spec.md)

- [x] 2.1 Compare the two recall paths and baseline duplicate, dated, conflicting and oversized records under distinct caller scopes. Include disabled recall and an unfamiliar agent definition.
- [x] 2.2 Share safe evidence preparation while keeping permission resolution at the caller. Preserve corrections, realm checks, graph attribution and explicit recall limits. Retain existing failure and omission behavior.
- [x] 2.3 Verify no unauthorized facts, extra classifier calls or Quick Chat budget regressions. Report evidence bytes, fact coverage and combined follow-up costs.

## 3. A19 — Tool execution reliability

Independent of context policy · [Acceptance](specs/managed-tool-reliability/spec.md)

- [x] 3.1 Capture managed redirection, chaining, quoted data, unsupported result fields, hook denial and valid shell controls through the real parser and card validator.
- [x] 3.2 Align descriptions and supported examples with validation. Return bounded actionable failures before effects. Preserve existing authorization, ordinary shell behavior and retry limits.
- [x] 3.3 Test a corrected attempt, exactly one authorized publication and zero side effects on refusal. Measure avoidable failed calls and rounds with a state-dependent fake provider. Separate deterministic validation from model compliance.

## 4. A09 — Managed job lifecycle

Preserve S08 process controls and A19 validation · [Acceptance](specs/managed-local-jobs/spec.md)

- [x] 4.1 Define the explicit agent invocation and owner status/cancel path, lifecycle transitions, durable identity and crash boundaries. Inspect existing receipts and controls. Complete any contract and generated binding work first.
- [x] 4.2 Implement admission, one launch per accepted call, scoped reads, cancellation, durable terminal state and safe restart reconciliation. Preserve deadlines, hooks, scrubbing, output bounds, session removal and existing foreground behavior.
- [x] 4.3 Race-test duplicate delivery, cancellation versus exit, timeout, revoked access, cross-ward denial, startup failure, stale process identity and crashes around launch. Verify no implicit retry or leaked resources and exercise the real product path.

## 5. A10 — Event-driven monitoring

Requires A09 · [Acceptance](specs/managed-local-jobs/spec.md)

- [x] 5.1 Instrument a silent job and a noisy batch with fake time, provider counters, interruption and reconnect. Record the existing polling cost separately from useful command duration.
- [x] 5.2 Implement local completion waits and bounded progress through the existing timeline and SSE path. Coalesce intermediate samples, persist terminal state and release waiters and subscriptions on every exit.
- [x] 5.3 Prove zero monitoring-only model requests, bounded queue growth, immediate terminal delivery and idempotent replay under slow consumers, failure, cancellation and restart. Run combined regression checks across all five slices, including an unfamiliar agent with no engine special case.
