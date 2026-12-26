---
id: openspec.changes.skills-decision-model.design
title: Skills decision model — design
type: change
area: openspec
status: active
summary: The shape of the change across its eight slices; each slice's own design is in its plan under docs/architecture/design.
tags: [openspec, skills, chat, prompts]
updated: 2026-12-23
---
## Context

The design, the measurements behind it and the bands are in
`docs/architecture/design/skills-decision-model.md`. Each slice has a plan of its own there
(`skills-decision-model-s<N>-<name>.md`), reviewed by a second model before it is built; the
plan records the review's findings, their dispositions and the outcome.

## Goals / Non-Goals

- Goals: a per-turn decision with a budget; a proposer that never decides; a cacheable prompt.
- Non-Goals: storing, editing or authoring skills; ward skills, which the ward plane already reads.

## Decisions

- The proposer comes in tiers; tier one is retrieval with no model. A local model ships only if it beats tier one on the labelled set (S3, S5).
- S0 comes first because pinning into an unstable head buys nothing.

## Risks / Trade-offs

Recorded per slice in its plan.
