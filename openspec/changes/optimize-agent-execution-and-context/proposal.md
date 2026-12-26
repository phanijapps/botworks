---
id: openspec.changes.optimize-agent-execution-and-context.proposal
title: Faster agent turns and smaller requests
type: change
area: openspec
status: active
summary: Reduce repeat generation, long shell waits and context costs while keeping conversations recoverable.
tags: [openspec, chat]
updated: 2026-12-25
---
# Proposal

## Why

In 155 historical agent turns the median turn took 62.2 seconds and the median final request used 119,410 input tokens. Most shell calls took a fraction of a second, yet 107 calls longer than a minute accounted for 88% of recorded shell time.

## What Changes

- Establish a reproducible baseline before changing execution. Measure preparation, model rounds, tools, delivery and cumulative token use per completed task.
- Bound history reads and model-facing context. Retain durable messages and accessible evidence, protect instructions and preserve continuity after restart.
- Detect stalled tool loops, reduce unnecessary waits and overlap only explicitly independent reads.
- Shorten Quick Chat preparation and deliver eligible agent answers progressively. Keep the existing workspace layout and controls.
- Answer recall questions from sufficient local evidence before launching research. Bound cumulative work per send and distinguish last-response usage from conversation and historical totals.

## Capabilities

### New Capabilities

- `turn-performance` measures request phases and verifies comparable workloads. It also defines usage across Quick Chat clears.
- `working-context` governs history retrieval, evidence, continuity and stable prefixes.
- `tool-execution-efficiency` governs repeated work, process waits and safe concurrency.
- `response-delivery` covers Quick Chat admission, recall scope, cumulative turn budgets and incremental agent answers.

### Modified Capabilities

None. Existing attachment, agent launch, generated surface, connector and publication guarantees remain binding.

## Impact

The work spans the engine, store, product shell tools and daemon chat service. Only S10, S10B and S11 may change client delivery or state handling. Public HTTP or SSE changes require an OpenAPI delta and generated clients first. S10B may correct usage labels and values in the existing panel. No visual redesign, new hosted service, credential changes, destructive migration or live-provider benchmark is proposed.

See the [design](design.md) and [implementation slices](tasks.md). S01 is the first independent delivery.
