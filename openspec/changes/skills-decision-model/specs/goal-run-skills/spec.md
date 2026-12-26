---
id: openspec.changes.skills-decision-model.specs.goal-run-skills.spec
title: Goal run skills — spec
type: change
area: openspec
status: active
summary: A goal run may load a skill by name under the rules a Quick Chat load follows, its children included under one allowance; the prompt's roster names skills without paths and points at the verb.
tags: [openspec, skills, research, prompts]
updated: 2026-12-24
---
## Purpose

How a goal run — and the agents it delegates to — reads a skill, and what every run's prompt says about them.

## ADDED Requirements

### Requirement: A goal run may load a skill by name

A goal run's plane SHALL offer `karta skill load NAME` wherever it lists and searches skills, under the same admission and hook review as a Quick Chat load, with roots resolved at admission from the session's active ward. An agent with `skills: false` SHALL NOT be offered the verb. A refusal SHALL name the limit and tell the model to go on with what it has.

#### Scenario: A run loads a skill

- **WHEN** a goal run's model runs `karta skill load NAME` for a skill its roster lists
- **THEN** the tool row carries the skill's instructions, and the run's later steps can draw on them

#### Scenario: The run's allowance is spent

- **WHEN** a root run and its children have made eight loads
- **THEN** the ninth is refused, naming the run's limit

### Requirement: One allowance per root run

A root run and its delegated children SHALL share one allowance — eight loads and 384 KiB — carried on the run's context. A load SHALL be charged when it is delivered; a headroom refusal costs nothing.

#### Scenario: Children draw on the same allowance

- **WHEN** a child agent loads a skill
- **THEN** it counts against the root run's allowance, not a fresh one

### Requirement: The roster is lean and names the verb

A goal run's prompt SHALL list at most sixteen skill rows as name and description, without paths, each description capped at 200 runes; its first line SHALL say to load a skill with `karta skill load NAME`, how to find one no row matches, and that a loaded skill is procedure that grants no access, tool or consent.

#### Scenario: The roster in the prompt

- **WHEN** a goal run begins with skills offered
- **THEN** its system message lists the skill rows without their paths, and names the verb
