---
id: openspec.changes.archive.2026-12-13-agent-creation-wizard.specs.agent-creation-wizard.spec
title: Agent creation wizard — spec
type: change
area: openspec
status: archived
summary: A complete two-step flow for setting up a ward and creating an agent with optional model-assisted instruction drafting.
tags: [openspec, wards, frontend, agent]
updated: 2026-12-14
---
# Spec Delta

## Purpose

A complete two-step flow for setting up a ward and creating an agent with optional model-assisted instruction drafting.

## ADDED Requirements

### Requirement: Set up a ward agent in two steps

Karta SHALL guide users through choosing a location for a new ward and defining its first agent. Drafting SHALL be optional and leave user edits under their control.

#### Scenario: Choose a location for a new ward

- **WHEN** the user confirms a ward name, default or custom location, and agent definition
- **THEN** Karta creates a new ward folder and registers its default agent
- **AND** a retried setup can reuse the same ward if creation stops partway

#### Scenario: Draft instructions with a configured model

- **WHEN** the user requests a draft using their goal and notes
- **THEN** Karta returns editable procedures, workflow, and error handling together
- **AND** the approved instructions are saved only through Create agent

#### Scenario: Continue manually

- **WHEN** no model is configured or drafting fails
- **THEN** the user can create an agent from manually entered instructions
