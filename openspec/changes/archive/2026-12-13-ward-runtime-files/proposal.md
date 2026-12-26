---
id: openspec.changes.archive.2026-12-13-ward-runtime-files.proposal
title: Ward runtime files — proposal
type: change
area: openspec
status: archived
summary: Portable ward guidance and agent instructions, scoped Alaya access and local daily history.
tags: [openspec, memory, recall, wards]
updated: 2026-12-14
---
# Ward runtime files

## Why

Portable ward guidance and agent instructions, scoped Alaya access and local daily history.

## What Changes

Keep legacy inline agent instructions compatible. Read bounded ward-relative prompt and guidance files through the ward host seam. Alaya opt-out gates recall and writes independently of MEMORY.md. Project durable run outcomes into one daily JSONL record in the ward.

## Capabilities

### New Capabilities

- `ward-runtime-files` covers ward runtime files.

### Modified Capabilities

None.

## Impact

Karta product workflows and their daemon contracts.
