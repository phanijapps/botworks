---
id: openspec.changes.archive.2026-12-16-unify-agent-prompt-authoring.proposal
title: Unify agent prompt authoring — proposal
type: change
area: openspec
status: archived
summary: Create Agent and Configure Agent expose different instruction fields, and the browser assembles its own prompt preview.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-19
---
# Proposal

## Why

Create Agent and Configure Agent expose different instruction fields, and the browser assembles its own prompt preview. An author should be able to define an agent from the same fragments in either flow and see the authored prompt the runtime will use.

## What Changes

- Give the Create wizard and two-page Configure editor the same authored fields for Identity, Soul, Goal, Procedure, Workflow, Tools & memory, Guardrails, and optional Verification.
- Add a local, read-only compile preview. Use it in Create Review and Configure's compiled prompt pane. The daemon and named-agent execution share the compiler and persona-resolution rules.
- Store Identity and Soul as text under `operating_instructions` in the agent YAML. Import Markdown into the matching field in either authoring flow. Keep JSON as the API format and continue reading existing Soul sidecars for compatibility.
- Preserve legacy prompts, current ward setup and recovery, guided Generative UI defaults, and separate enforcement of runtime permissions.

## Capabilities

### New Capabilities

- **agent-prompt-authoring** — Shared agent fragments, canonical authored prompt preview, and consistency through save and execution.

### Modified Capabilities

None.

## Impact

Add a contract-first preview endpoint, an additive prompt patch for Configure saves, and new section choices for explicit Create wizard drafting. Extend the registry's YAML persistence to write Soul alongside the other instruction fragments, and reuse the prompt-kind renderer and named-agent execution path. Update the Create and Configure views in the shared desktop and browser frontend, with conformance tests for persistence and model-request parity.
