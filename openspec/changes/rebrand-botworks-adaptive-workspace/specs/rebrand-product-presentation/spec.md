---
id: openspec.changes.rebrand-botworks-adaptive-workspace.specs.rebrand-product-presentation.spec
title: Rebrand product presentation — spec
type: change
area: openspec
status: active
summary: The Botworks distribution SHALL use the approved display name Botworks, the lowercase presentation wordmark, and the exact icon assets frozen in docs/design-docs/botworks-reference/.
tags: [openspec, providers, desktop, frontend]
updated: 2026-12-19
---
# Spec Delta

## ADDED Requirements

### Requirement: The Botworks distribution uses the approved identity
The Botworks distribution SHALL use the approved display name Botworks, the lowercase presentation wordmark, and the exact icon assets frozen in `docs/design-docs/botworks-reference/`. Applying the identity SHALL retain the existing repeatable brand manifest workflow.

#### Scenario: Inspect the web and native product
- **WHEN** the Botworks build opens in a browser or desktop window
- **THEN** the title, app mark and wordmark match the approved reference
- **AND** the browser favicon, desktop icon, loading/recovery views and shipped metadata use the same identity at the appropriate size

#### Scenario: Upgrade an existing installation
- **WHEN** the user opens Botworks against an existing Karta home
- **THEN** the public identity changes while executable names, application identifiers, history, agents, provider credentials and saved preferences remain available
