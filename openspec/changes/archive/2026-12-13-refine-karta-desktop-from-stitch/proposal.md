---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-from-stitch.proposal
title: Refine karta desktop from stitch — proposal
type: change
area: openspec
status: archived
summary: Karta already supports agent chats, ward-backed agent creation, schedules, and memory.
tags: [openspec, memory, wards, skills]
updated: 2026-12-14
---
# Refine Karta’s desktop workspace from the Stitch export

## Why

Karta already supports agent chats, ward-backed agent creation, schedules, and memory. The Stitch export suggests a clearer reading order across these surfaces, with its strongest ideas in the chat inspector, agent directory, and New Agent wizard. Both Stitch definition mockups place their primary action below the fold at Karta’s 960 × 640 desktop minimum, so the refresh needs to preserve Karta’s existing visible footer.

## What Changes

- Establish a shared visual rhythm for navigation, headers, controls, dividers, and selected rows. Evaluate the export’s dark and light palette as a refinement to the existing Warm Paper theme.
- Align the chat title, transcript, and composer, and tighten the gutters on compact workspace pages. Give the transcript and composer priority. Present run outcomes, tool activity, and delegations in the existing Work inspector using live data.
- Use one model menu in the conversation header across Chrome and WebKitGTK, with provider grouping and keyboard selection.
- Make the Agents directory easier to scan and keep New Chat and the two-step New Agent workflow grounded in Karta’s current agent and ward behavior. Keep wizard actions visible at the desktop minimum.
- Improve the reading order of schedule rows and memory connections. Carry the same form and list treatment into Skills and Add Provider.

## Capabilities

### New Capabilities

- `desktop-workspace-presentation` covers how Karta presents conversations, agent setup, and the surrounding workspace in native and browser windows.

### Modified Capabilities

## Impact

The Svelte workspace and shared UI styles change. Existing routes, Wails window chrome, API contracts, storage, provider credential handling, and saved UI preferences stay in place. The proposal introduces no runtime dependencies.
