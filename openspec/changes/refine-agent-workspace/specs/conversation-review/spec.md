---
id: openspec.changes.refine-agent-workspace.specs.conversation-review.spec
title: Conversation review requirements
type: change
area: openspec
status: active
summary: Let users inspect published results and continue from a saved answer.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Spec Delta

## Purpose

Let users inspect published results and continue from a saved answer.

## ADDED Requirements

### Requirement: Connect answers to verified results

Completed answers SHALL expose only attributable revisions and sources. Text-only work SHALL remain useful without creating an artifact.

#### Scenario: Published revision
- **WHEN** a completed answer owns a verified published revision and five unique citations
- **THEN** one inline preview opens that exact revision, Review 5 sources reaches the matching links and replay does not duplicate the preview

#### Scenario: Ambiguous or unavailable file
- **WHEN** a file belongs only to the conversation or a preview cannot render
- **THEN** unattributed items stay in Outputs, verified items with failed previews retain authorized open or download controls and the response stays readable

#### Scenario: Text answer and revision
- **WHEN** a text-only response has no associated file and the user selects Request changes
- **THEN** the composer receives focus with its draft intact and no automatic send, and empty Outputs offers a return to the answer

#### Scenario: Interrupted work
- **WHEN** a run stops before publication or a reply mentions an unverified path
- **THEN** no fabricated preview, readiness claim, evidence score or file count appears
