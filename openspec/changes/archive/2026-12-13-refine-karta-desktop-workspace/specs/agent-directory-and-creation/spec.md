---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-workspace.specs.agent-directory-and-creation.spec
title: Agent directory and creation — spec
type: change
area: openspec
status: archived
summary: Make agents easy to distinguish and launch while keeping their authored definitions accessible during configuration.
tags: [openspec, chat, desktop, frontend]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Make agents easy to distinguish and launch while keeping their authored definitions accessible during configuration.

## ADDED Requirements

### Requirement: Readable agent directory

The directory SHALL show a stable agent mark, name, and readable purpose, and offer labeled Chat and Configure actions.

#### Scenario: Browse similar agents

- **WHEN** a user browses agents with similar names or long descriptions
- **THEN** each row exposes the agent's purpose and the same mark identifies the agent in the directory and chat

#### Scenario: Agent list fails

- **WHEN** the roster cannot be loaded or refreshed
- **THEN** the view shows the failure and a retry action, preserving previously loaded rows when available

### Requirement: Compact YAML-backed creation

Create and Configure SHALL lead with display name, purpose, and instructions. The agent name and YAML file identity SHALL be discoverable, with advanced fields and the YAML preview available through labeled disclosures.

#### Scenario: Create at the minimum desktop size

- **WHEN** a user opens New Agent at 960 × 640 with the largest supported UI text size
- **THEN** all fields are reachable, the primary and cancel actions remain visible while scrolling, and invalid input is explained beside the affected field

#### Scenario: Inspect the authored definition

- **WHEN** a user expands the YAML preview after editing identity, instructions, or advanced options
- **THEN** the preview reflects the draft that will be saved through the existing API
- **AND** changing an existing agent's display name preserves its file identity and existing settings
