---
id: openspec.changes.archive.2026-12-15-manage-agent-component-catalog.specs.agent-component-catalog.spec
title: Agent component catalog — spec
type: change
area: openspec
status: archived
summary: Let workspace operators build reusable layouts from installed components and control when agents can use them, while keeping previous results readable.
tags: [openspec, wards, providers, frontend]
updated: 2026-12-19
---
# Agent Component Catalog

## Purpose

Let workspace operators build reusable layouts from installed components and control when agents can use them, while keeping previous results readable.

## ADDED Requirements

### Requirement: Operators can compose and preview layouts
Karta SHALL provide a component library where the operator can create a draft from a blank layout or a duplicate, arrange supported blocks, define typed inputs, and preview the result locally. Built-in layouts SHALL be available as duplication sources.

#### Scenario: Duplicate a built-in layout
- **WHEN** an operator duplicates a built-in sequence for a Sports Research recap
- **THEN** Karta opens an independent draft with editable blocks and input bindings

#### Scenario: Preview before publishing
- **WHEN** an operator enters sample values in the layout preview
- **THEN** Karta renders the draft with the same components used in the conversation
- **AND** the preview remains local and does not invoke an agent or a provider

### Requirement: Publishing makes valid layouts available at runtime
Karta SHALL validate and publish a reusable layout from installed components. The operator SHALL choose whether the layout is offered to all eligible ward agents or a selected set. A run SHALL use the published catalog revision it received at startup.

#### Scenario: Publish for Finance only
- **WHEN** an operator publishes Portfolio Snapshot for a Finance agent
- **THEN** Finance can discover and use it on its next eligible run without restarting Karta
- **AND** other agents cannot use it

#### Scenario: An invalid definition is rejected
- **WHEN** a draft requests unsupported behavior, references a missing field, or exceeds the catalog bounds
- **THEN** Karta shows the relevant validation error and retains the previously published version

#### Scenario: Two windows edit the same layout
- **WHEN** the second window attempts to publish from a stale revision
- **THEN** Karta preserves the newer version and the second window’s draft

#### Scenario: An agent name is reused
- **WHEN** a selected agent is deleted and a different agent is registered under the same name
- **THEN** the replacement receives no individually granted layouts from the previous registration unless the operator selects it

### Requirement: Published revisions preserve old conversations
Karta SHALL retain sufficient versioned information to render a previously saved card using the layout it was published with. Retiring or changing a layout SHALL affect future catalog availability.

#### Scenario: Revise a layout used in a conversation
- **WHEN** an operator publishes an updated layout
- **THEN** the next eligible run sees the update and existing cards retain their original presentation

#### Scenario: Retire a layout while an agent is running
- **WHEN** an operator retires a layout that an eligible run already received
- **THEN** the current run can finish with its pinned version and subsequent runs no longer receive the retired layout

#### Scenario: Preview a layout that contains visuals
- **WHEN** an operator adds a chart, image, or sticker block to a layout
- **THEN** Settings can preview it with local sample values
- **AND** published image layouts bind a ward attachment at run time

#### Scenario: Start a layout from an installed component
- **WHEN** an operator opens Settings → Components
- **THEN** installed component types are visible alongside the layout library
- **AND** selecting a type opens a new draft with that component already added
