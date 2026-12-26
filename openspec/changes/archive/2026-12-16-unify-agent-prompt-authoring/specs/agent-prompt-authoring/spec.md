---
id: openspec.changes.archive.2026-12-16-unify-agent-prompt-authoring.specs.agent-prompt-authoring.spec
title: Agent prompt authoring — spec
type: change
area: openspec
status: archived
summary: Give agent authors one set of editable fragments and a trustworthy preview of the text those fragments contribute to a run.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-19
---
# Agent prompt authoring

## Purpose

Give agent authors one set of editable fragments and a trustworthy preview of the text those fragments contribute to a run.

## ADDED Requirements

### Requirement: Shared authoring fields
Create Agent and Configure Agent SHALL expose the same instruction fragments for Identity, Soul, Goal, Procedure, Workflow, Tools & memory, Guardrails, and Verification. Create SHALL retain guided steps and Configure SHALL retain its two-page layout. Guided creation SHALL require Goal, Workflow, and Guardrails. The other fragments SHALL be optional.

#### Scenario: An author creates and reopens an agent
- **WHEN** the author fills the fragments, creates the agent, and opens Configure
- **THEN** each saved fragment appears in its corresponding editor with its authored text intact
- **AND** edits to Purpose alone preserve the separately authored runtime Goal

#### Scenario: An author drafts a section
- **WHEN** the author requests a draft in Create from an eligible configured model
- **THEN** only the requested section is proposed using the supplied goal and selected authoring context
- **AND** acceptance is explicit, and a failure or obsolete result preserves the current text

### Requirement: Authoritative local preview
Karta SHALL compile unsaved Create and Configure drafts through one read-only daemon endpoint. The preview SHALL show the authored agent block, its persona source, and the distinction between that block and the context added at run time.

#### Scenario: A draft is incomplete or the preview is unavailable
- **WHEN** a draft is incomplete but contains valid fragment values
- **THEN** the preview includes its populated sections and Save still enforces its own validation
- **AND** when the service fails or an older response arrives after an edit, the client does not present that result as current or enable copying it as the current prompt

#### Scenario: An agent uses an inherited persona
- **WHEN** an authored agent leaves Soul empty or resets a custom Soul
- **THEN** preview and execution resolve the persona from the effective local prompt kind with the same rules
- **AND** an unavailable required source produces an actionable preview error without fabricating persona text

#### Scenario: A draft is compiled before ward setup
- **WHEN** the user previews a new agent for a prospective ward
- **THEN** preview can render authored text without creating, linking, or replacing a ward or agent
- **AND** it makes no model calls and returns no live memory, tool inventory, or session data

### Requirement: Stable source and save semantics
Karta SHALL store authored Identity and custom Soul text under `operating_instructions` in the agent YAML manifest. Preview SHALL use the same prompt-field normalization and patch semantics as Save. The compiled text SHALL be derived. Karta SHALL continue to load existing manifests that reference a legacy Soul file.

#### Scenario: Markdown is imported into the agent definition
- **WHEN** the author imports valid Identity or Soul Markdown and saves it from either authoring flow
- **THEN** reopening or running the agent uses its saved inline text even if the original file has moved
- **AND** the stored text round-trips verbatim, including line endings and terminal newlines

#### Scenario: Two Soul inputs are supplied
- **WHEN** a mutation request supplies both the legacy top-level JSON Soul and the nested Soul
- **THEN** the daemon rejects the ambiguous request and preserves the saved definition

#### Scenario: A legacy client creates a ward-backed agent with a custom Soul
- **WHEN** the client submits its existing guided setup request with top-level JSON Soul
- **THEN** setup follows the existing legacy ward-backed flow while saving the custom Soul in its canonical YAML location

#### Scenario: A legacy Soul is carried into the manifest
- **WHEN** an agent with a referenced Soul file receives a revision-checked edit that changes a manifest-authored prompt value or a compatible older update that changes its Soul
- **THEN** the saved YAML carries the effective Soul inline or clears it if the author selected inheritance
- **AND** a failed write leaves the original definition usable, settings-only edits and unchanged older-client readbacks keep the existing reference, and the old Markdown file stays intact

#### Scenario: Partial changes and stale revision
- **WHEN** the author previews or saves an update that omits a prompt field or fragment or explicitly clears it
- **THEN** the omitted fragment is retained and an explicit empty string clears the named fragment
- **AND** a stale base revision returns a conflict without replacing the user's draft or the saved agent

#### Scenario: A configured kind is omitted or reset
- **WHEN** a new-style patch targets an agent that uses a non-default prompt kind
- **THEN** preview and Save retain its kind when omitted or switch to the default kind when explicitly cleared
- **AND** clients using the older update shape keep the semantics of that shape

#### Scenario: An existing agent uses older instructions
- **WHEN** an older agent is previewed or edited
- **THEN** its existing inline or dedicated ward-backed instructions remain effective unless changed explicitly
- **AND** a shared ward fallback is labeled as ward guidance and appears at most once in the model request

#### Scenario: A legacy ward prompt source changes during editing
- **WHEN** an explicit legacy prompt edit uses a source revision that no longer matches the target's text, source selection, or ward location, including a switch to shared fallback with identical text
- **THEN** the daemon reports a conflict and leaves the current source and draft intact
- **AND** an ordinary fragment save never rewrites either the dedicated prompt or shared ward rules

### Requirement: Preview and execution parity
The ordered authored block produced for an unchanged definition and unchanged local prompt sources SHALL match the authored block passed to the model when that agent is invoked in chat, by a schedule, or through eligible delegation. Runtime context and authorization SHALL follow their existing rules.

#### Scenario: The source stays the same from review to execution
- **WHEN** a draft is previewed, saved, reopened, and executed against the same effective sources
- **THEN** each path uses the identical authored block with each section included once
- **AND** a subsequent save changes the next run's block while an in-flight run continues using its pinned authored input

#### Scenario: A delegated agent uses a custom Soul
- **WHEN** an eligible child with a custom Soul runs without rendering an enclosing prompt kind
- **THEN** the authored compiler uses that Soul and the saved fragments without adding root-only kind validation to the child

#### Scenario: An operator changes a local prompt source
- **WHEN** an inherited prompt kind or its source text changes after preview
- **THEN** the next preview and the next applicable run use the newly resolved local source
- **AND** the previous preview represents the sources read when it was compiled
