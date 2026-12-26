---
id: docs.architecture.design.index
title: Design documents
type: index
area: architecture
status: archived
summary: This is the index of Karta’s design rationale and historical decisions.
tags: [reference, connector, providers, desktop, wails, frontend]
updated: 2026-12-19
---
# Design documents

This is the index of Karta’s design rationale and historical decisions.

| Document | Status | Read for |
| --- | --- | --- |
| [Botworks brand and adaptable desktop](botworks-desktop-concept.md) | Approved visual reference; proposed implementation | Brand mark, window modes and Wails integration. |
| [Outputs, Log and context window](context-window-inspector-plan.md) | Implemented and packaged | Inspector navigation, animated context usage and sequential delivery slices. |
| [Novice journey implementation](novice-journey-implementation.md) | Implemented and packaged | Sequential slices, approved prototype interactions and acceptance criteria. |
| [Core beliefs](core-beliefs.md) | Current | Principles that guide day-to-day changes. |
| [Founding brief](founding-brief.md) | Founding record | The original problem and architecture rationale, not a current feature inventory. |
| [Repository layout](repository-layout.md) | Ratified baseline | The original package boundaries and ratchet. Its tree predates the removal of `shards/engine` and engine consolidation. |
| [Connector implementation delivery record](connector-delivery-record.md) | Archived delivery | Completed slices, verification, current behavior and remaining provider/transport work. |
| [Connector UX Spec v1](connector-ux-spec-v1.md) | Implemented within the stated profiles | Language-independent package presentation, setup guidance, usage documentation and sequenced operator UX. |
| [Connector lifecycle and automatic resume](connector-resume-policy.md) | Implemented (Linux managed profile) | Durable enabled intent, safe worker generation recovery, lifecycle races and startup UX. |

Use [Architecture (`../../ARCHITECTURE.md`) for the tree that ships and
[Engineering Rules](../../rules-index.md) for the rules behind the gates.
Read current behavior in the [product docs](../../reference/contracts.md) and
proposed work in [Plans](../../../PLANS.md). Git history holds the earlier
documentation and OpenSpec files.
