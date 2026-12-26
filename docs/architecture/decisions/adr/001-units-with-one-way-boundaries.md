---
id: docs.architecture.decisions.adr.001-units-with-one-way-boundaries
title: The repository is units with one-way boundaries
type: adr
area: architecture
status: active
summary: Five kinds of unit — zh, shards, engines, daemon, product — each may import only what its kind allows; the gates enforce it mechanically.
tags: [architecture, boundaries]
updated: 2026-12-23
---
# ADR 001: The repository is units with one-way boundaries

**Status:** accepted

## Context

The repository began as `frontend/` + `backend/` with a donor tree of copied code and no mechanical boundary: a shard could reach a product, the engine's framework leaked everywhere, and nothing failed when it did.

## Decision

The tree is units with one-way import rules: zh imports nothing outside itself; a shard imports zh and itself; an engine imports zh, shards and itself, and only engines import Eino; the daemon composes them; a product composes the daemon; the window is a client. Each rule is enforced by `task gates` or `task hygiene`, each enforcement plant-falsified.

## Consequences

A cross-unit need becomes a seam or a slot, never an import. Adding a unit kind or a fifth zh package is a constitution decision, not a `git mv`. The donor tree was deleted once both binaries passed the conformance suite.

## Sources

[The layout design](../../design/repository-layout.md); the constitution, "Repository Map"; rules 6.1–6.6.
