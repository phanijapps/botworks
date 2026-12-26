---
id: openspec.changes.archive.2026-12-13-skills-workspace-navigation.specs.skills-workspace-navigation.spec
title: Skills workspace navigation — spec
type: change
area: openspec
status: archived
summary: Karta SHALL expose Skills at /skills, immediately after Agents in the workspace sidebar.
tags: [openspec, skills, frontend, agent]
updated: 2026-12-14
---
## ADDED Requirements

### Requirement: Workspace navigation for Agents and Skills

Karta SHALL expose Skills at `/skills`, immediately after Agents in the workspace sidebar. Settings SHALL omit Agents and Skills. Agents SHALL continue to use the existing directory and creation workflow.

#### Scenario: Moving between workspace views

- **WHEN** a user selects Skills from the sidebar or opens `/skills` directly
- **THEN** Karta shows Skills in the workspace and marks its navigation row current
- **AND** navigation remains available in compact and drawer modes

### Requirement: Read-only skill library and local import

Karta SHALL allow users to browse installed workspace skills and read their details. The library SHALL use the same layout and theme tokens as the Agents directory. Import skill SHALL be its primary action. The view SHALL omit editing, deletion, and marketplace browsing.

#### Scenario: Reading a skill

- **WHEN** a user selects an installed skill
- **THEN** Karta displays its description and read-only `SKILL.md` content

#### Scenario: Importing a local archive

- **WHEN** a user chooses a `.skill` or `.zip` file
- **THEN** Karta displays its preview and requires confirmation before import
- **AND** after a successful import Karta opens the imported skill
