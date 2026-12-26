---
id: openspec.changes.archive.2026-12-13-ward-lifecycle.proposal
title: Ward lifecycle — proposal
type: change
area: openspec
status: archived
summary: Stable ward locations and identity across creation, adoption, moves, and relinking.
tags: [openspec, wards, session, contract]
updated: 2026-12-14
---
# Ward lifecycle

## Why

Stable ward locations and identity across creation, adoption, moves, and relinking.

## What Changes

Keep the existing ward name as the session and agent reference. Persist a portable ID marker in `.zbot/` and map the name and ID to a canonical path in `~/.zbot/config/wards.yaml`. Use the existing ward host, policy and vault exclusion for mutations. Add a workspace management surface without restoring a top-level Wards destination.

## Capabilities

### New Capabilities

- `ward-lifecycle` covers ward lifecycle.

### Modified Capabilities

None.

## Impact

Karta product workflows and their daemon contracts.
