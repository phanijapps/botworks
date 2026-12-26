---
id: openspec.changes.archive.2026-12-18-add-connectors-from-git.specs.git-connector-import.spec
title: Git connector import — spec
type: change
area: openspec
status: archived
summary: Give desktop users a main-sidebar workflow to review and add a connector from a Git URL.
tags: [openspec, connector, session, desktop]
updated: 2026-12-19
---
## Purpose

Give desktop users a main-sidebar workflow to review and add a connector from a Git URL.

## ADDED Requirements

### Requirement: Sidebar discovery and desktop authorization

The app SHALL expose Connectors in its primary workspace navigation. The local desktop session SHALL use scoped credential bootstrap for connector management. Remote browsers SHALL receive no bootstrap authority.

#### Scenario: The desktop user opens Connectors

- **WHEN** the desktop launches its own product daemon and the user chooses Connectors
- **THEN** they can review a Git URL without typing an operator token

### Requirement: Review and install a Git connector

Karta SHALL accept a credential-free HTTPS Git URL, validate a repository-root connector descriptor, and show the exact commit and declared runtime, setup, and capabilities before import. The confirmed import SHALL install that staged revision and create a setup entry without executing repository code or granting worker capabilities.

#### Scenario: Add a reviewed repository

- **WHEN** an authorized operator confirms the reviewed commit
- **THEN** the connector appears in its local inventory with declared settings and a pinned package
- **AND** no package code has executed during review or installation

#### Scenario: Review is invalid or conflicts with an existing connector

- **WHEN** a URL, descriptor, package path, or confirmation is invalid, or the connector ID already belongs to a registration
- **THEN** no existing registration or installed package is overwritten

### Requirement: Review and install a local connector ZIP

Karta SHALL let the operator choose a ZIP file from the filesystem. Review SHALL validate a root connector manifest, bounded archive size, entrypoint, and file paths. The confirmation SHALL install the reviewed package by SHA-256 under the active Karta home and create setup without executing package code.

#### Scenario: Confirm a reviewed ZIP

- **WHEN** an authorized operator selects a valid ZIP, reviews it, and confirms its digest
- **THEN** Karta saves the reviewed files and preserves the selected original archive
- **AND** the imported connector receives no runtime authority

#### Scenario: An existing ID or expired review blocks import

- **WHEN** the reviewed ZIP ID already exists or the selected review is no longer cached
- **THEN** Add rejects the confirmation and leaves existing registrations and files unchanged

### Requirement: Enable a local read-action connector

An authorized local operator SHALL be able to explicitly activate an installed read-action package with a chosen eligible agent and scope. Activation SHALL check recorded file integrity, grant only declared read operations, generate a new scoped credential and confirm the manifest before reporting success.

#### Scenario: Enable an imported Echo connector

- **WHEN** the operator confirms activation for the selected agent and scope
- **THEN** Karta starts the trusted local worker and the declared echo action is callable by that agent
- **AND** reviewing or importing without activation approval never starts it

#### Scenario: Worker launch ends

- **WHEN** the managed worker exits or the daemon shuts down
- **THEN** its credential is revoked and the connection is disabled until explicitly activated again

### Requirement: Install and enable with explicit approval

Karta SHALL offer immediate activation by default when a reviewed package is eligible for managed startup. The operator SHALL select an eligible agent and scope before confirming installation and activation. A failed startup SHALL retain the installed connector for retry. Repeated identical install approvals SHALL return the recorded result without another start. The local connector detail SHALL provide a usage guide sourced from the installed bounded README.md and available grants.

#### Scenario: Install an eligible connector

- **WHEN** the operator accepts the default enable option and chooses an agent and scope
- **THEN** Karta installs the reviewed package and starts its managed worker
- **AND** the connector is reported enabled only after its manifest is received
