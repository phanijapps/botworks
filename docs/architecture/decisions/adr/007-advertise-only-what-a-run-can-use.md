---
id: docs.architecture.decisions.adr.007-advertise-only-what-a-run-can-use
title: Advertise only what a run can use
type: adr
area: architecture
status: active
summary: `karta help` derives its verbs from the current run's tool inventory; a withheld tool is not merely hidden in the UI, it is not offered to the model.
tags: [architecture, agent, skills]
updated: 2026-12-23
---
# ADR 007: Advertise only what a run can use

**Status:** accepted

## Context

Tools withheld from a run by policy were still listed in help and in the prompt, so the model called them and was refused, wasting rounds and misleading the person.

## Decision

The run's tool inventory is the single source of what the model is offered; `karta help` and the prompt's roster derive from it, and a conformance scenario proves a scripted model is offered exactly the detected shell tool definitions.

## Consequences

What the window shows as possible is what the run can do. Withholding a capability is one decision in one place.

## Sources

[The design choices](../../../ux/ux.md), "Advertise only what a run can use".
