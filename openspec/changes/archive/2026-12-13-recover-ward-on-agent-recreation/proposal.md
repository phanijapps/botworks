---
id: openspec.changes.archive.2026-12-13-recover-ward-on-agent-recreation.proposal
title: Recover ward on agent recreation — proposal
type: change
area: openspec
status: archived
summary: Agent deletion removes its manifest while leaving the ward registration and files available for reuse.
tags: [openspec, memory, wards, chat]
updated: 2026-12-14
---
# Recover a ward when recreating an agent

## Why

Agent deletion removes its manifest while leaving the ward registration and files available for reuse. The New Agent wizard always requests a new ward, so a missing, moved, or already populated folder can stop recreation at a generic conflict even when the requested agent name is free.

## What Changes

- Inspect the chosen ward name and folder during setup and show the recovery actions that fit their current state.
- Let a user reuse or relink a ward, initialize an existing folder, or rebuild a missing folder in its registered location with its original identity.
- Offer a separate, explicitly confirmed replacement of the ward’s entire `.zbot/` directory when the directory exists and is eligible for reset. Name the path and data affected before confirmation.
- Preserve the ward’s model locality and routing during recovery. Treat a missing or unreadable prior policy as local-only until the user makes an explicit locality choice.
- Recheck the recovery choice on save and make setup safe to retry after validation, filesystem, or agent-manifest failures.

## Capabilities

### New Capabilities

- `ward-agent-recovery` covers location recovery and confirmed runtime replacement during agent setup.

### Modified Capabilities

## Impact

The New Agent wizard, daemon setup contract, and product ward lifecycle and runtime storage are affected. Update the OpenAPI contract first and regenerate bindings. Agent deletion keeps its current manifest-only semantics. A reset is scoped to the selected ward’s runtime directory, while chat history and Alaya use their existing storage and lifecycle.
