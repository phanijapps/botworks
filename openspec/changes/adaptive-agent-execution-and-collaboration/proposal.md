---
id: openspec.changes.adaptive-agent-execution-and-collaboration.proposal
title: Adaptive agent execution and collaboration
type: change
area: openspec
status: active
summary: Focus follow-ups, improve evidence and tool reliability, and supervise authorized local jobs.
tags: [openspec, chat]
updated: 2026-12-25
---
# Proposal

## Why

S12 found that retaining continuity increased estimated input for both long-history controls. Agents also spend model rounds correcting invalid commands and checking long-running local processes, even when no decision is needed.

## What Changes

Deliver the [five priorities](../../../PLANS.md#adaptive-agent-execution-and-collaboration) in their original order. Each serves current and future agents through existing permissions and capabilities.

1. A04 selects relevant exchanges for narrow follow-ups while preserving required instructions and evidence.
2. A03 prepares compact, dated memory for authorized agent scopes.
3. A19 prevents avoidable managed-command and result-card errors.
4. A09 gives authorized long work durable identity, cancellation and restart reconciliation.
5. A10 delivers bounded local progress and completion without model polling.

The other 15 slices remain in the backlog, including cross-agent sharing, autonomous coordination, checkpoint resume and resource scheduling. No changes to individual agent definitions, layout or credentials.

## Capabilities

### New Capabilities

- `agent-evidence-selection` governs which eligible history and recalled evidence reach a request.
- `managed-tool-reliability` defines validation and recovery for malformed operations.
- `managed-local-jobs` defines ownership, lifecycle and delivery of progress for supervised work.

### Modified Capabilities

None. Preserve the previous performance initiative's history, usage, delivery and authorization guarantees. Existing tool and publication contracts remain valid.

## Impact

The engine prepares requests and coordinates tools. The product controls local processes. The daemon owns persistence and client access through the existing storage and contract boundaries. Public changes begin in OpenAPI. Use the [design](design.md) and [slice checklist](tasks.md) for entry points and acceptance tests.
