---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-workspace.specs.schedule-workspace.spec
title: Schedule workspace — spec
type: change
area: openspec
status: archived
summary: Help operators understand when scheduled work runs, choose who runs it, and inspect the correct run history.
tags: [openspec, frontend, scheduler, agent]
updated: 2026-12-14
---
# Spec Delta

## Purpose

Help operators understand when scheduled work runs, choose who runs it, and inspect the correct run history.

## ADDED Requirements

### Requirement: Accurate schedule configuration

The schedule form SHALL expose readable cadence controls, preserve custom cron and missed-run behavior, and let the operator select optional configured agents and models.

#### Scenario: Create or edit with assigned values

- **WHEN** the operator selects an agent and model and saves a schedule
- **THEN** the existing create or update request carries those exact values and the returned schedule displays them

#### Scenario: Review timing and outcome

- **WHEN** a schedule has a next occurrence and a previous scheduler outcome
- **THEN** the list shows the next run with its time zone and shows the previous outcome separately, using the daemon's values

### Requirement: Predictable schedule history and dialogs

Schedules SHALL expose an explicit History action for the selected schedule and use the shared dialog interaction.

#### Scenario: Open history for a different schedule

- **WHEN** the operator opens History while another conversation is active
- **THEN** Karta opens the selected schedule's conversation or displays an explicit no-history state if that schedule has never run

#### Scenario: Dismiss a schedule dialog

- **WHEN** a keyboard user opens New schedule, Edit schedule, or a removal confirmation
- **THEN** focus moves into the dialog, Escape dismisses it when safe, and focus returns to its opener or the next surviving control

#### Scenario: A list or delete request fails

- **WHEN** the list cannot be refreshed or a delete request fails
- **THEN** the view distinguishes failure from an empty list, preserves the existing rows, and offers recovery at the place the failure occurred
