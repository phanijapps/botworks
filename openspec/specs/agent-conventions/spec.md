# agent-conventions Specification

## Purpose

Governs the AGENTS.md constitution layer that every coding agent working in the z-Bot repository loads — the always-on architectural rules that keep agent-driven development aligned with the founding architecture brief.

## Requirements

### Requirement: Root constitution file

The repository root SHALL provide an `AGENTS.md` that states the four global rules from the architecture brief: local-first storage, contract-first API development, a channel-agnostic core, and mandatory eventbus emission.

#### Scenario: Agent session starts at repo root

- **WHEN** a coding agent opens a session with the repository root as working directory
- **THEN** the root `AGENTS.md` is loaded and states all four global rules

#### Scenario: Local-first storage rule

- **WHEN** a change plans where persistent state lives
- **THEN** the constitution directs all persistent state under `~/.zbot/` (data database and configuration tree)

#### Scenario: Contract-first API rule

- **WHEN** a change plans to add an HTTP endpoint without a contract update
- **THEN** the constitution's contract-first rule directs the plan to update `contracts/openapi.yaml` before server handlers

#### Scenario: Channel-agnostic core rule

- **WHEN** a proposed change adds a UI, CLI, Wails, or messaging-plugin import inside a core package
- **THEN** the constitution identifies it as a violation of the channel-agnostic core rule

#### Scenario: EventBus emission rule

- **WHEN** the constitution is consulted about agent steps, delegations, tool calls, hook decisions, or compaction events
- **THEN** it requires each to emit an event to the internal eventbus

### Requirement: Frontend constitution file

The repository SHALL provide `agent-jk/ui/AGENTS.md` (the product's UI;
there is no top-level UI directory) stating: Svelte 5 runes only (no legacy `$:` or `export let`
syntax); FSD import direction `app` → `features` → `entities` → `shared`
with no cross-feature imports; and API access only through the generated
client.

#### Scenario: Agent works inside frontend/

- **WHEN** a coding agent's task touches files under `agent-jk/ui/`
- **THEN** `agent-jk/ui/AGENTS.md` is loaded and its scope rules apply in addition to the root constitution

#### Scenario: Frontend change uses legacy syntax

- **WHEN** a proposed frontend change introduces Svelte 4 reactive syntax (`$:` or `export let`)
- **THEN** the frontend constitution identifies it as a violation

#### Scenario: Cross-feature import

- **WHEN** a proposed frontend change imports one feature from another feature
- **THEN** the frontend constitution identifies it as a violation of the FSD import rules

#### Scenario: Hand-rolled API call

- **WHEN** a proposed frontend change calls the daemon API outside the generated client
- **THEN** the frontend constitution identifies it as a violation

### Requirement: Constitution is the authoritative rule record

The AGENTS.md files SHALL be the authoritative statement of the architecture brief's rules, and SHALL be updated in the same change that alters any rule they encode.

#### Scenario: Architecture rule changes

- **WHEN** a change modifies a rule the constitution encodes (for example, the dependency graph gains a package)
- **THEN** the corresponding AGENTS.md file is updated within that same change
