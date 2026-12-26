---
id: docs.architecture.decisions.adr.005-wards-are-a-seam
title: Wards are a seam, not an import
type: adr
area: architecture
status: active
summary: The engine runs hosted sessions against `zh/domain.WardHost`, asked by ward name; the product owns the vault and the engine never computes a vault path.
tags: [architecture, wards]
updated: 2026-12-23
---
# ADR 005: Wards are a seam, not an import

**Status:** accepted

## Context

The engine needed to read a ward's skills and folders, and the obvious way — importing the product's ward tools, or building a path from the vault root — would have coupled it to a product and to a directory layout.

## Decision

The product owns the vault; the engine mounts the "wards" slot through `domain.WardProvider` and asks the seam by ward NAME (`LocalOnlyWard`, `LocalOnlyTemplate`, `OrchestratorModel`). `WardView` is `{Name, Dir}` — `Dir` for reading what the ward holds, never for writing. With no provider bound the slot is off: a goal run completes and no ward tool is offered.

## Consequences

Wards never cross in memory (R1), ward deletion removes the ward with its sessions and its memory realm, and the reference implementation the engine tests run against (`lib/wardtest`) is faithful where it matters.

## Sources

The constitution, "Wards are a seam, not an import"; [the knowledge-graph proposal](../../design/knowledge-graph-proposal.md), Part R.
