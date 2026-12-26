---
id: openspec.changes.archive.2026-12-15-add-generative-agent-surfaces.proposal
title: Add generative agent surfaces — proposal
type: change
area: openspec
status: archived
summary: Agents return different kinds of work.
tags: [openspec, wards, providers, session]
updated: 2026-12-19
---
# Proposal

## Why

Agents return different kinds of work. A research brief, a finance comparison, a sports recap, and a WhatsApp thread summary deserve different layouts that are easy to scan and inspect. Give opted-in agents a shared way to compose those layouts inside a conversation.

## What Changes

- Add an opt-in Generative UI setting for any ward agent. Use Deep Research, finance, sports research, and a WhatsApp workflow as first-release test cases.
- Let the agent attach one read-only result card to its final answer. A shared catalog supports summaries, metrics, tables, timelines, sources, and optional recorded review links.
- Use a constrained A2UI v1.0 profile over Karta’s current API and Timeline Tree. Render the profile with Karta’s Svelte components in the browser and Wails.
- Keep the written answer available as a fallback in every workflow. Preserve the distinction between a reviewer completing a run and the findings it returned.
- Support WhatsApp workflow previews inside Karta. Treat delivery inside WhatsApp as a separate channel adapter that uses WhatsApp’s supported message formats and the written fallback.

## Capabilities

### New Capabilities

- `generative-agent-surfaces` — Agent opt-in, generated read-only results, provenance, and durable replay.

### Modified Capabilities

## Impact

The change touches the agent settings contract, root-run dispatch, transcript persistence, Timeline Tree, and the Svelte transcript. It uses the existing provider, session, and Bash infrastructure. First-release controls are local UI interactions. External channel delivery, forms that submit work, and live agent-driven updates are deferred.
