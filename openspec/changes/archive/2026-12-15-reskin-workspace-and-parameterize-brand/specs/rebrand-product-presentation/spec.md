---
id: openspec.changes.archive.2026-12-15-reskin-workspace-and-parameterize-brand.specs.rebrand-product-presentation.spec
title: Rebrand product presentation — spec
type: change
area: openspec
status: archived
summary: Allow the product's future public name and icon to be applied consistently across its visible surfaces through one repeatable repository command.
tags: [openspec, providers, session, desktop]
updated: 2026-12-19
---
# Spec Delta

## Purpose

Allow the product's future public name and icon to be applied consistently across its visible surfaces through one repeatable repository command.

## ADDED Requirements

### Requirement: A brand manifest drives all owned presentation outputs
The repository SHALL provide one offline command that takes a brand manifest and applies its name, icon, and metadata to the owned web and desktop presentation outputs. Reapplying the same manifest SHALL produce the same bytes.

#### Scenario: A maintainer applies a new brand
- **WHEN** a valid manifest and supported assets are supplied
- **THEN** the web shell, native window, loading screen, accessibility labels, and shipped package display resources use the supplied brand
- **AND** generated presentation resources agree across clients

#### Scenario: The supplied brand or asset is invalid
- **WHEN** validation finds a missing required field, malformed value, or unsupported asset
- **THEN** the command reports the input error and leaves existing files untouched

#### Scenario: A maintainer checks for drift
- **WHEN** the command runs in check mode with generated files out of date
- **THEN** it reports drift without writing files

### Requirement: Rebranding preserves installed and persisted identity
Applying the presentation brand SHALL preserve stable executable names, operating-system app identifiers, local data and preferences, credential namespaces, and API or protocol identifiers.

#### Scenario: A user opens a renamed build in an existing installation
- **WHEN** the updated build opens against the user's existing home
- **THEN** the new display name appears and the existing sessions and preferences are still available
- **AND** the user is not asked to migrate data or reconfigure providers
