---
id: openspec.changes.archive.2026-12-15-manage-agent-component-catalog.proposal
title: Manage agent component catalog — proposal
type: change
area: openspec
status: archived
summary: Karta operators should be able to reuse a good agent result layout and add more layouts over time.
tags: [openspec, wards, frontend, agent]
updated: 2026-12-19
---
# Proposal

## Why

Karta operators should be able to reuse a good agent result layout and add more layouts over time. Today the Generative UI proposal starts with a bundled catalog, so adding another named layout would require a code change.

## What Changes

- Add Settings → Components, a workspace library for composing reusable layouts from Karta’s installed building blocks.
- Let an operator duplicate a layout or create one, arrange its blocks, define what data it accepts, preview it with sample values, and publish it without rebuilding or restarting Karta.
- Let the operator offer a published layout to every eligible agent or to selected ward agents. New runs pick up catalog changes.
- Keep published revisions identifiable and protect playback of earlier cards after editing or retirement.

## Capabilities

### New Capabilities

- `agent-component-catalog` — Author, preview, publish, scope, and retire reusable agent layouts.

### Modified Capabilities

## Impact

Depends on the result renderer and publication path in [Generative UI (`../add-generative-agent-surfaces/proposal.md`). Adds daemon-owned local catalog data, generated catalog API bindings, a Settings surface, and per-run catalog selection. Custom rendering code and agent-triggering actions require shipped Karta support.
