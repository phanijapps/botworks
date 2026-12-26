---
id: openspec.changes.archive.2026-12-15-reskin-workspace-and-parameterize-brand.tasks
title: Reskin workspace and parameterize brand — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Retain the approved image and functional captures as the acceptance baseline.
tags: [openspec, memory, skills, chat]
updated: 2026-12-19
---
# Tasks

## 1. Reference fidelity and shared styling

- [x] 1.1 Retain the approved image and functional captures as the acceptance baseline. Set viewport and native chrome assumptions and document the permissible control differences.
- [x] 1.2 Introduce independently themed surface roles. Implement the signature light and dark variants and map existing themes to compatible values. Verify saved preferences, first paint, High Contrast, and supported font sizes.
- [x] 1.3 Apply the reference composition and typography to the shell, navigation, chat index, conversation, composer, and Work panel. Extend the same tokens to Agents, agent setup and configuration, Skills, Schedules, Memory, Settings, dialogs and drawers.
- [x] 1.4 Apply the approved result treatment to supported card blocks and keep the written answer first in the reading order. Preserve tables, charts, carousel controls, full-size images, review details, source expansion, and historical card replay.

## 2. Behavior and platform parity

- [x] 2.1 Keep the existing model choice and agent model precedence and verify model options, selection, active override, empty catalog, connection errors, and long labels.
- [x] 2.2 Verify New chat selection and dismissal, Quick Chat, agent history, composer status and Stop availability, settings return, keyboard navigation, and conversation actions.
- [x] 2.3 Verify resize, focus recovery, overflow, Work and Context, and theme persistence in Chromium and native WebKit. Compare the 1400 × 870 desktop result with the approved image and record accepted differences. Verify 960 px and narrow web layouts.

## 3. One-command rebrand

- [x] 3.1 Inventory public-facing names, accessible labels, document metadata, marks, launcher and installer display resources. Define the brand manifest and document stable identifiers.
- [x] 3.2 Implement the offline apply and check commands with strict validation, staging, deterministic output, and rollback or recovery. Generate web, desktop, and relevant current product copy from the committed manifest.
- [x] 3.3 Verify a test rebrand across browser and packaged desktop resources, including existing homes and stored preferences. Restore the shipped Karta manifest after testing and add drift verification. Run frontend, desktop, and applicable repository checks.

## 4. Reference fidelity follow-up

- [x] 4.1 Match the approved full-width top band and conversation measure, verify the labelled Work control and responsive layout, and confirm the running app opens with the approved palette and panel widths.
