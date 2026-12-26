---
id: docs.architecture.decisions.adr.003-one-engine-behind-a-seam
title: One engine, behind a seam
type: adr
area: architecture
status: active
summary: Engines are separate modules behind `zh/domain.AgentEngine`; today there is exactly one, einohand, and only code under engines/ imports Eino.
tags: [architecture, agent]
updated: 2026-12-23
---
# ADR 003: One engine, behind a seam

**Status:** accepted

## Context

Two agent frameworks were mounted at once (an ADK spine and einohand); the daemon named concrete types and the product imported both.

## Decision

Engines are chess engines behind one protocol: each its own module, mounted by the composition root on the seam-typed slot. The daemon's closure carries exactly one engine — `zbot/engine/einohand`, since the spine was retired — and `daemon/boot` is the one code outside `engines/` that names its concrete type, asserted once per recipe. Only code under `engines/` imports Eino; the engine's `lib/` is Eino-free.

## Consequences

The seam separates runtime from callers; it does not imply an engine picker (a product boundary). A second engine would be a module under `engines/` and a recipe change, nothing else.

## Sources

[The design choices](../../../ux/ux.md), "One production engine, still behind a seam"; rules 5.1 and 6.6.
