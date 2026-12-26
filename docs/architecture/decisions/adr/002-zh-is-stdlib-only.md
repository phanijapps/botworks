---
id: docs.architecture.decisions.adr.002-zh-is-stdlib-only
title: zh is stdlib-only
type: adr
area: architecture
status: active
summary: The harness imports the standard library and nothing else; a package that needs a third-party import lives in a shard or in the engine's lib.
tags: [architecture, boundaries, go]
updated: 2026-12-23
---
# ADR 002: zh is stdlib-only

**Status:** accepted

## Context

zh was first allowed "stdlib plus what we need", and the engine's kernel packages were nearly placed inside it — a boundary that admits exceptions is not one.

## Decision

zh is stdlib-only, with no third-party `require` in its `go.mod`. A package that needs a third-party import lives in a shard (`textutil`/`typeref`, which need `golang.org/x/text`, live in the memory shard) or in `engines/einohand/lib`. Every zh package carries `purity_test.go`.

## Consequences

The boundary decides where a package lives before any weight argument. zh has exactly four packages.

## Sources

The constitution, "Repository Map"; rule 6.1.
