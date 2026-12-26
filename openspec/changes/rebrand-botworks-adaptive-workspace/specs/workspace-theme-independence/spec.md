---
id: openspec.changes.rebrand-botworks-adaptive-workspace.specs.workspace-theme-independence.spec
title: Workspace theme independence — spec
type: change
area: openspec
status: active
summary: Botworks SHALL render the approved workspace structure for every supported theme and scheme.
tags: [openspec, chat, desktop, frontend]
updated: 2026-12-19
---
# Spec Delta

## MODIFIED Requirements

### Requirement: Palette changes preserve the approved workspace
Botworks SHALL render the approved workspace structure for every supported theme and scheme. Palette changes SHALL preserve the title bar, navigation arrangement, adaptive layout, inline model selector and context meter, composer, result hierarchy, Outputs and Log.

#### Scenario: Switch themes in a populated conversation
- **WHEN** the user chooses another palette with the viewport, typography, mode and layout preferences fixed
- **THEN** workspace geometry, result presentation and available controls stay consistent
- **AND** visible colors update to the selected palette

#### Scenario: Open with a saved alternate theme
- **WHEN** a browser or desktop client starts with a saved alternate palette, with unavailable preferences, or with an unrecognized theme ID
- **THEN** the approved workspace renders with the chosen or fallback palette
- **AND** an unrecognized saved ID remains stored until the user selects another theme

#### Scenario: Restore the approved visual defaults
- **WHEN** a user requests the approved default appearance and layout
- **THEN** the reference palette, typography, panel geometry and initial Workbench composition are restored through the existing preference ownership boundary

### Requirement: A theme supplies all workspace color roles
Botworks SHALL supply complete, accessible color roles for the chrome, navigation, chat list, reading surface, composer, Outputs and Log, context window, result cards, Monitor and relevant states in every installed theme and scheme.

#### Scenario: Switch from Signature to High Contrast
- **WHEN** the user switches to High Contrast and opens a saved result
- **THEN** the card retains its heading, measurements and controls with legible contrast and visible focus
- **AND** colors from the previous theme do not persist in the card or shell
