---
id: openspec.changes.adaptive-agent-execution-and-collaboration.design
title: Five execution improvements
type: change
area: openspec
status: active
summary: Scope, implementation seams, measurement criteria and rollback for the five prioritized slices.
tags: [openspec, chat]
updated: 2026-12-25
---
# Design

## Context

The S12 draft for `optimize-agent-execution-and-context` compared synthetic long histories with S01. Cumulative estimated input rose from 6,441 to 15,196 for agent history and 2,931 to 14,544 for chat history. Earlier turns now retain continuity evidence. Returning to the old counts by losing corrections would invalidate the comparison. Reproduce the finished S12 controls before changing code. See [current behavior](../../../docs/product/product.md) and [execution architecture](../../../docs/architecture/technical.md).

## Goals / Non-Goals

Reduce work per correct answer, avoid preventable tool retries and let local jobs wait without model intervention. Keep the [remaining work](../../../PLANS.md#adaptive-agent-execution-and-collaboration) deferred. No new agent category, global classifier, private vault scan, automatic retraining, persistent shared shell, extra provider or UI redesign.

## Decisions

### A04 — Select only safe historical context

Start in engines/einohand/goal_driver.go at history and rebuiltHistory, lib/store/window.go, engine clearing and daemon/chat/history.go. Use existing authorized windows and current policy. Form complete exchanges before scoring. Pin every protected instruction, correction, unresolved commitment, required replay group, active attachment, unread result and relevant source. Apply deterministic selection only to material the policy permits reducing. Keep original sequence, source references and the user's ability to reopen evidence. Keep stored rows untouched. Fall back to the full eligible window on ambiguity, cross-topic comparisons or unresolved dependencies. Preserve hard input refusal and user steering. No added classifier or summary call.

Measure both original history controls and a new narrow follow-up with unrelated evidence. Publish exact request counts, estimated cumulative input and required-fact checks for each. Require a reduction on eligible long histories. If the existing controls are entirely protected, show the protected breakdown and prove savings on the new matched fixture rather than editing the baseline.

### A03 — Share formatting without widening scope

Quick Chat uses daemon/chat/recall.go and daemon/boot/researchpath.go. Agent runs call alayaRecallFn in daemon/boot/engine_einohand.go via rootPromptInputs in engines/einohand/run_prepare.go. Factor common preparation where both callers can use it without upward imports. Pass the authorized scope explicitly. Preserve ward visibility, graph versus memory provenance, active corrections, record limits and the distinction between saved and valid dates. Apply a measured byte allowance to complete facts, expose omissions without raw data and avoid duplicate representation. Resource-index rows remain excluded. Keep Quick Chat's recall allowance and agent policy separate. A recall failure must follow the existing safe fallback.

### A19 — Guide before retrying

Use the existing Karta parser, capability definitions and result-card validator as authorities. Offer valid minimal forms via their existing help and model-facing descriptions. Identify unsupported redirection or chaining and unknown fields before dispatch. Distinguish quoted data from operators. Return a bounded reason with the permitted next step. Preserve hook review, denial precedence and S07 stall control. Never silently convert a managed refusal into a plain shell invocation, manufacture arguments or repeat a write. Compare the same scripted malformed intent before and after guidance with a valid control.

### A09 — Supervise one authorized operation

Use a deliberate managed execution path for eligible local work. Keep ordinary shell invocation, deadlines and platform controls unchanged. Bind the job to the originating session, execution, ward authority and accepted tool call. Reuse store transactions and tool receipts where compatible. Persist an opaque ID and accepted intent before launch. Repeated delivery of that same invocation returns existing state. A genuinely new authorized call gets its own identity.

Track accepted, running and terminal succeeded, failed, cancelled or interrupted outcomes. A cancellation request alone does not prove termination. Serialize finish and cancel against one terminal transition and release resources. A restart may reconcile a verifiable owner and outcome. Treat ambiguous ownership as interrupted, never signal a process by PID alone and never retry an uncertain launch. Preserve existing process-group cleanup and bounded output capture in agent-jk/wardtools. Keep retained metadata under the daemon home with existing session retention rules. Check current authority on read, control and evidence access. Store no additional raw commands, private output or credentials in telemetry.

### A10 — Wait locally and deliver progress

Connect the managed operation to the existing tool wait path. The engine waits on local completion or cancellation without asking the model to poll. Reuse shellWaitNotice, zh/eventbus, durable timeline IDs and daemon/server/events_handlers.go replay. For each job coalesce intermediate updates to at most one per second, suppress unchanged samples, and deliver terminal transitions immediately. Unknown progress stays unknown. Limit queues and clean up timers and subscriptions. Reconcile snapshots and replay by job identity and event order. A reconnect must never start a second process or a second synthesis. Permit inference for a real decision or requested final evaluation.

## Risks / Trade-offs

- Use synthetic fixtures in throwaway homes, fake clocks for deterministic waits and separate wall-time benchmarks. Pin seeds, provider behavior, environment and revisions. Repeat timing comparisons at least 30 times after warm-up. Separate cache usage from estimated input and useful computation from monitoring.
- Start public changes in contracts/openapi.yaml and run task codegen before producer or consumer edits. Keep new fields compatible with older clients. Preserve existing timeline, cancellation and delegated execution contracts.
- Roll back context and recall changes to existing eligible preparation. Retain strict command validation. Disable new job admission before rollback, settle active jobs and keep records readable. No destructive data migration or implicit process relaunch.
