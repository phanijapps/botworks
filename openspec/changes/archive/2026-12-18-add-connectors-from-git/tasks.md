---
id: openspec.changes.archive.2026-12-18-add-connectors-from-git.tasks
title: Add connectors from git — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Add the Git review and confirmation contracts and the connector-scoped desktop bootstrap.
tags: [openspec, connector, contract, desktop]
updated: 2026-12-19
---
## 1. Import and desktop access

- [x] 1.1 Add the Git review and confirmation contracts and the connector-scoped desktop bootstrap.
- [x] 1.2 Stage and validate an HTTPS Git commit, then install and register the reviewed package without running it.

## 2. Workspace integration

- [x] 2.1 Move Connectors to the primary sidebar and add the Git URL review form.
- [x] 2.2 Verify deployment, scope isolation, package path validation, and the browser workflow. Document the format.

## 3. Local ZIP source

- [x] 3.1 Add a loopback ZIP review contract and a filesystem picker alongside Git.
- [x] 3.2 Validate and pin the ZIP in the existing review flow, and verify that confirmation creates setup without worker authority or overwriting an existing connector.

## 4. Managed local read-action activation

- [x] 4.1 Expose eligible activation offers and explicit agent/scope grants in the Connectors UI.
- [x] 4.2 Start a local Unix worker with a fresh scoped credential and require manifest negotiation.
- [x] 4.3 Exercise launch, action invocation, shutdown, integrity checks and desktop activation.
