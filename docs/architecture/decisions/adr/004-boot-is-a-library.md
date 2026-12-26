---
id: docs.architecture.decisions.adr.004-boot-is-a-library
title: The composition recipe is a library; products are thin mains
type: adr
area: architecture
status: active
summary: `daemon/boot` composes every shard and the daemon over the plate; a product is a main that calls it with its bindings.
tags: [architecture, daemon]
updated: 2026-12-23
---
# ADR 004: The composition recipe is a library; products are thin mains

**Status:** accepted

## Context

Composition lived in a product's main, so a headless daemon could not exist without a product, and every product re-wired the same thing.

## Decision

`boot.Run(ctx, Config{…})` is the composition recipe as a library: it composes the capabilities over the plate (`compose`), binds the ward seams if and only if a provider is given, and mounts the product's UI when one is passed. `cmd/zbotd` is a ~10-line main with no vault; the product's main is ~12 lines that call the recipe with the vault bound and the UI embedded.

## Consequences

The same recipe serves the headless daemon and the product; the conformance suite proves both against the same scenarios.

## Sources

[The layout design](../../design/repository-layout.md), "What each binary is".
