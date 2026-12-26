---
id: docs.ux.rules.rule_01
title: The shell is one control per job
type: rule
area: ux
status: active
summary: Each panel has exactly one toggle and one resize path; nothing adds a second way to do either.
tags: [frontend, rules]
updated: 2026-12-23
rule_id: "ux.1"
---
# The shell is one control per job

Each panel has exactly ONE toggle (the navigation rail for the docked left panel, the header when it is hidden or on a narrow screen, and the header for the right panel; `⌘B` / `⌘J`) and ONE resize path (the `SplitHandle` separator — pointer drag AND keyboard, so no resize menu). A close button appears only inside a narrow-screen drawer, where the header toggle is off-screen. Nothing else may add a second way to do either.

Source: the UI constitution, "The shell is one control per job".
