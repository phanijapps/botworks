---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-from-stitch.specs.desktop-workspace-presentation.spec
title: Desktop workspace presentation — spec
type: change
area: openspec
status: archived
summary: Keep conversations, agent setup, and related workspace tools readable and usable across Karta’s native and browser windows.
tags: [openspec, memory, wards, providers]
updated: 2026-12-14
---
# Desktop workspace presentation

## Purpose

Keep conversations, agent setup, and related workspace tools readable and usable across Karta’s native and browser windows.

## ADDED Requirements

### Requirement: Conversation layout and agent selection

Karta SHALL keep the transcript and composer as the main reading column, use a consistent row size for the New chat and Quick Chat shortcuts, and preserve agent selection and session grouping.

#### Scenario: Start an agent chat

- **WHEN** a user opens New chat and selects an eligible agent
- **THEN** Karta opens the new session under that agent
- **AND** the picker also preserves its existing No agent and ward-default choices where available

#### Scenario: Browse agent chats

- **WHEN** a user expands an agent group or opens an existing session
- **THEN** Karta reveals or selects the requested history without creating another session
- **AND** companion agents are unavailable as chat destinations

### Requirement: Shared chat alignment and model picker

Karta SHALL align the start of the chat title, transcript, and composer and tighten outer gutters on compact workspace pages. The header SHALL offer the same themed model picker in Chrome and WebKitGTK.

#### Scenario: Select a model from the header

- **WHEN** a user opens the picker with a pointer or keyboard
- **THEN** the grouped choices use consistent dimensions and selection styles across clients
- **AND** selecting a model preserves its provider, while dismissing without a selection preserves the current model

#### Scenario: Change the conversation width

- **WHEN** the user resizes the workspace or changes the docked panels
- **THEN** the chat title and reading column stay aligned and the header controls remain reachable

### Requirement: Inspect work from a conversation

Karta SHALL present each run’s state and available metrics ahead of its step and delegation detail in Work. Context SHALL remain separately available.

#### Scenario: View work for a specific turn

- **WHEN** a user invokes View work from a conversation turn
- **THEN** the docked inspector or drawer opens to that turn with an accessible focus target
- **AND** the status, steps, delegations, and any displayed metrics come from that conversation’s data

#### Scenario: A run is incomplete or metrics are unavailable

- **WHEN** a run is active, fails, or lacks metrics
- **THEN** Work represents the available state and detail without reporting a fabricated outcome or measurement

### Requirement: Agent directory rows

Karta SHALL present each agent’s display name and available description as the main row content, with secondary configuration details and clearly labeled supported actions.

#### Scenario: Work with a listed agent

- **WHEN** the user opens Agents and inspects an agent row
- **THEN** Chat appears only for an eligible agent
- **AND** configuration and ward management remain discoverable through their existing actions

### Requirement: New Agent workflow

Karta SHALL lead with the choice of the configured default ward location or a custom folder. The next step SHALL define the agent and keep draft generation beside Goal. Both steps SHALL use the existing validation and creation flow.

#### Scenario: Choose a location

- **WHEN** the user changes the location choice or ward name
- **THEN** the wizard shows the resulting path as soon as one can be resolved
- **AND** creation uses that validated location and the current ward-backed defaults

#### Scenario: Draft and edit instructions

- **WHEN** the user has entered a goal, a default model is available, and the user invokes the AI action
- **THEN** the wizard drafts editable procedures, workflow, and error handling from the goal and optional notes
- **AND** the existing Alaya option and advanced previews remain available

#### Scenario: Use the wizard in a 960 × 640 window

- **WHEN** either step has more content than fits in the available viewport
- **THEN** the body scrolls independently and the step actions remain visible
- **AND** a keyboard user can reach every field and action without horizontal scrolling

### Requirement: Scan schedules and memory connections

Karta SHALL use aligned schedule rows ordered by schedule and cadence, next run, last known outcome, and available actions. Memory Connections SHALL keep entity details, relationships, and related records readable alongside the graph where space permits.

#### Scenario: Read schedules at smaller widths

- **WHEN** the schedule row no longer fits horizontally
- **THEN** its data and supported actions reflow with labels and reading order intact

#### Scenario: Inspect a memory entity

- **WHEN** the user selects an entity or follows a related record
- **THEN** the displayed relationships and sources reflect the selection
- **AND** graph placement or graph state does not hide the related record list

### Requirement: Consistent settings surfaces

Karta SHALL apply the same row, control, and dialog treatment to Skills and Add Provider while preserving their existing actions and validation.

#### Scenario: Set up a provider

- **WHEN** the user selects a credential method and enters provider details
- **THEN** the relevant fields and existing validation remain available
- **AND** the dialog actions remain reachable on a compact window

### Requirement: Theme and resize behavior

Karta SHALL retain the user’s appearance preferences and distinguish selected, hovered, focused, and disabled controls in every supported theme. The native shell SHALL keep operating-system chrome and its existing window behavior.

#### Scenario: Resize and change appearance

- **WHEN** the user resizes the workspace or changes the appearance or font-size preference
- **THEN** the workspace reflows without page-level horizontal overflow or obscured controls
- **AND** keyboard focus and selection are recognizable independently of hue
