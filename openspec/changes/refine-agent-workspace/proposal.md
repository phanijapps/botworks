---
id: openspec.changes.refine-agent-workspace.proposal
title: Refine the Botworks agent workspace
type: change
area: openspec
status: active
summary: Keep two-level navigation while improving task launch, steering and review.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Proposal

## Why

A narrow New chat menu splits agent names, and the Log squeezes a reviewer name into fragments. In a completed research turn the transcript showed two delegations while Log reported one, making the execution record difficult to trust.

## What Changes

- Keep the existing rail, Chats sidebar, window controls and bottom composer. Refine reading width, typography, agent status and Quick Chat starters.
- Make agent choice searchable and steering distinguishable from follow-up messages.
- Reconcile per-turn counts and show actual progress, delegated work and technical detail at different levels.
- Surface published revisions, sources and follow-up actions alongside answers, including a text-only path.
- Track eight delivery slices with explicit checks in [the backlog](tasks.md).

## Capabilities

### New Capabilities

- `conversation-workspace` covers readable conversation layout, starters and composer controls.
- `run-inspection` covers reconciled counts, progress and delegated activity.
- `run-steering` covers instruction delivery and recovery.
- `conversation-review` covers answer-linked deliverables and revisions.

### Modified Capabilities

- `agent-chat-launch` gains searchable selection and compact agent status while preserving existing row actions.

## Impact

Scope is the shared browser and Wails UI under `agent-jk/ui`, its tests and product guidance. No backend changes, new data collection, automatic agent work or navigation restructuring. Preserve the separate adaptive-workspace change and its reference obligations. The proposed visual measurements require reconciliation with that baseline before rollout.
