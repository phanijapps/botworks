---
id: openspec.specs.git-connector-import.spec
title: git-connector-import Specification
type: spec
area: openspec
status: active
summary: Give desktop users a main-sidebar workflow to review and add a connector from a Git URL.
tags: [openspec, connector, session, desktop]
updated: 2026-12-19
---
# git-connector-import Specification

## Purpose

Give desktop users a main-sidebar workflow to review and add a connector from a Git URL.

## Requirements

### Requirement: Sidebar discovery and desktop authorization

The app SHALL expose Connectors in its primary workspace navigation. The local desktop session SHALL use scoped credential bootstrap for connector management. Remote browsers SHALL receive no bootstrap authority.

#### Scenario: The desktop user opens Connectors

- **WHEN** the desktop launches its own product daemon and the user chooses Connectors
- **THEN** they can review a Git URL without typing an operator token

### Requirement: Review and install a Git connector

Karta SHALL accept a credential-free HTTPS Git URL, validate a repository-root connector descriptor, and show the exact commit and declared runtime, setup, and capabilities before import. The confirmed import SHALL install that staged revision and create a setup entry. Review and ordinary install SHALL grant no authority or execute package code.

#### Scenario: Add a reviewed repository

- **WHEN** an authorized operator confirms the reviewed commit
- **THEN** the connector appears in its local inventory with declared settings and a pinned package
- **AND** no package code has executed without explicit activation approval

#### Scenario: Review is invalid or conflicts with an existing connector

- **WHEN** a URL, descriptor, package path, or confirmation is invalid, or the connector ID already belongs to a registration without an approved compatible replacement
- **THEN** no existing registration or installed package is overwritten

### Requirement: Review and install a local connector ZIP

Karta SHALL let the operator choose a ZIP file from the filesystem. Review SHALL validate a root connector manifest, bounded archive size, entrypoint, and file paths. The confirmation SHALL install the reviewed package by SHA-256 under the active Karta home and create setup. Review and ordinary install SHALL grant no execution authority.

#### Scenario: Confirm a reviewed ZIP

- **WHEN** an authorized operator selects a valid ZIP, reviews it, and confirms its digest
- **THEN** Karta saves the reviewed files and preserves the selected original archive
- **AND** the imported connector receives no runtime authority

#### Scenario: An existing ID or expired review blocks import

- **WHEN** the reviewed ZIP ID already exists without an approved compatible replacement, or the selected review is no longer cached
- **THEN** Add rejects the confirmation and leaves existing registrations and files unchanged

### Requirement: Enable a local read-action connector

An authorized local operator SHALL be able to explicitly activate an installed read-action package with a chosen eligible agent and scope. Activation SHALL check recorded file integrity, grant only declared read operations, generate a new scoped credential and confirm the manifest before reporting success.

#### Scenario: Enable an imported Echo connector

- **WHEN** the operator confirms activation for the selected agent and scope
- **THEN** Karta starts the trusted local worker and the declared echo action is callable by that agent
- **AND** reviewing or importing without activation approval never starts it

#### Scenario: Worker launch ends

- **WHEN** the managed worker exits or the daemon shuts down
- **THEN** its current credential is revoked and the worker stops
- **AND** a qualifying automatic-start approval remains durable and permits a fresh validated generation
- **AND** a manual start requires a new activation after the daemon restarts

### Requirement: Install and enable with explicit approval

Karta SHALL offer immediate activation by default when a reviewed package is eligible for managed startup. The operator SHALL select an eligible agent and scope before confirming installation and activation. A failed startup SHALL retain the installed connector for retry. Repeated identical install approvals SHALL return the recorded result without another start. The local connector detail SHALL provide a usage guide from the bounded installed README.md and declared and effective capabilities. Automatic startup SHALL be an explicit default-selected choice when supported.

#### Scenario: Install an eligible connector

- **WHEN** the operator accepts the default enable option and chooses an agent and scope
- **THEN** Karta installs the reviewed package and starts its managed worker
- **AND** the connector is reported enabled only after its manifest is received

### Requirement: Reviewed package metadata and integrity

Karta SHALL accept optional versioned declarative UX metadata validated against the runtime descriptor. A metadata-bearing package SHALL include a bounded README. The daemon SHALL anchor approved package identity and content.

#### Scenario: The installed guide or manifest changes

- **WHEN** the approved manifest or guide digest no longer matches
- **THEN** Karta reports the integrity problem and withholds altered approved metadata or documentation

### Requirement: Compatible package replacement and rollback

Karta SHALL support reviewed replacement and rollback for a compatible stopped and drained single-connection managed read-action package. It SHALL retain anchored inactive versions and require explicit confirmation for inactive copy removal.

#### Scenario: An enabled connector is selected for an update

- **WHEN** the user reviews a replacement while enabled intent or unresolved work remains
- **THEN** replacement is blocked until the connector is disabled and drained

#### Scenario: An inactive retained version is restored

- **WHEN** an operator confirms a valid reviewed rollback
- **THEN** Karta preserves registration identity, rotates authority and requires fresh execution approval for the restored version
- **AND** it retains the replaced anchored version within the retention bound
