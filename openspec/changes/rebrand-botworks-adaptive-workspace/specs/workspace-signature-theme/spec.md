---
id: openspec.changes.rebrand-botworks-adaptive-workspace.specs.workspace-signature-theme.spec
title: Workspace signature theme — spec
type: change
area: openspec
status: active
summary: Botworks SHALL render the approved signature appearance in docs/design-docs/botworks-reference/.
tags: [openspec, chat, session, desktop]
updated: 2026-12-19
---
# Spec Delta

## MODIFIED Requirements

### Requirement: The signature appearance matches the approved workspace
Botworks SHALL render the approved signature appearance in `docs/design-docs/botworks-reference/`. At reference Workbench size and default settings, brand, typography, colors, spacing, bounds, radii and hierarchy SHALL match the frozen render. Browser and native desktop SHALL share the same workspace composition.

#### Scenario: A completed agent chat opens in the signature light theme
- **WHEN** the reference conversation is displayed at 1280 × 740 logical pixels with the default visual settings
- **THEN** the 45 px title bar, 67 px navigation rail, 205 px chat index, 743 px conversation column and 265 px inspector follow the measured reference
- **AND** the result, composer, model picker, context meter, Outputs and Log match the corresponding reference states
- **AND** existing conversation and navigation actions remain reachable

#### Scenario: Compare browser and native rendering
- **WHEN** both clients display the deterministic reference at matching logical size, typography and content
- **THEN** shared workspace bounds match the frozen geometry within 1 CSS px and approved solid surface colors match the reference sRGB values
- **AND** visible deviations from the approved reference are captured and explicitly accepted before delivery

#### Scenario: A browser viewport cannot dock Work
- **WHEN** the client narrows below the approved docking range
- **THEN** Outputs and Log remain accessible through the responsive drawer interaction and the conversation stays readable without page-level horizontal overflow

### Requirement: Appearance changes preserve workspace operations
The reskin SHALL preserve current chat, model selection, agent configuration, navigation, generated result viewing, Outputs, Log and context-window interactions in the browser and native desktop client.

#### Scenario: An agent chat has a pinned model
- **WHEN** a pinned agent chat opens and the user selects an available session override
- **THEN** the current precedence rules determine the effective model and the interface accurately shows the result
- **AND** switching to another conversation does not carry an override across sessions

#### Scenario: New chat chooser is dismissed
- **WHEN** a user opens and exits the existing chooser without choosing
- **THEN** no conversation is created and focus returns to New chat

#### Scenario: A running agent becomes terminal
- **WHEN** a stoppable run completes, fails, is interrupted, or is cancelled
- **THEN** Stop disappears according to the existing run state rules

#### Scenario: A saved result is reopened
- **WHEN** a conversation replays a card from an earlier turn
- **THEN** the written answer and result remain readable and available card controls still work

#### Scenario: The context window opens in Focus or Workbench
- **WHEN** the user opens the inline context meter
- **THEN** the window displays the measured context and actual reclaim events for the selected execution
- **AND** the model picker, input, Stop and Send remain reachable
