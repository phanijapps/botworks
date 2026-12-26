---
id: docs.architecture.decisions.adr.008-the-brand-is-generated
title: The brand is generated; identifiers stay
type: adr
area: architecture
status: active
summary: User-facing names and presentation assets are generated from one manifest; code identifiers, daemon and CLI names and storage paths do not change with the brand.
tags: [architecture, brand]
updated: 2026-12-23
---
# ADR 008: The brand is generated; identifiers stay

**Status:** accepted

## Context

A product rebrand could have renamed code identifiers, the daemon and CLI, and `~/.zbot/` — a migration of every install for a change in presentation.

## Decision

The display brand is generated from `branding/brand.json` and reaches user-facing code only through the generated name and assets. Existing identifiers — `zbot`, `zbotd`, `zbot-reviewer`, `~/.zbot/` — remain; the rebrand authorizes no API or data migration. `task brand:check` verifies the generated assets.

## Consequences

A future brand is a manifest change. The compatibility cost of the old names is accepted in exchange for never breaking an install.

## Sources

The constitution, "Product Identity"; [the rebrand workflow](../../../../branding/README.md).
