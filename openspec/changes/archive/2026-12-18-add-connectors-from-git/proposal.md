---
id: openspec.changes.archive.2026-12-18-add-connectors-from-git.proposal
title: Add connectors from git — proposal
type: change
area: openspec
status: archived
summary: Operators need a direct way to add a connector built by someone else.
tags: [openspec, connector, session, desktop]
updated: 2026-12-19
---
## Why

Operators need a direct way to add a connector built by someone else. Connector management belongs in the main sidebar. Connectors can be imported from an HTTPS Git repository or a locally selected ZIP.

## What Changes

- Move Connectors from Settings to a primary sidebar page.
- Review a connector manifest at an exact Git commit or ZIP SHA-256, then explicitly add the package and its setup entry.
- Authorize the desktop's connector UI through a scoped local browser session without asking for the CLI operator token.

## Capabilities

### New Capabilities

- `git-connector-import` covers desktop authorization, manifest review, and installing a pinned local package from Git.

## Impact

Adds connector management endpoints, managed local Git package storage, and a desktop bootstrap credential. Add installs a package and registers its declared setup. Worker activation, account linking, upgrades, and rollback have separate lifecycles.
