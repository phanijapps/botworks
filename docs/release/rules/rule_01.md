---
id: docs.release.rules.rule_01
title: Verified after the final edit
type: rule
area: release
status: active
summary: A change lands only with task verify green after its last edit — no skipped tests, no stubs in critical paths.
tags: [release, rules, testing]
updated: 2026-12-23
rule_id: "release.1"
---
# Verified after the final edit

A task is not done until every applicable box of the constitution's Definition of Done is true, and `task verify` is green **after the final edit** — no skipped tests, no `TODO` stubs left in critical paths, no live network calls in unit tests. Never claim a task complete from reading code alone: run the commands and inspect the output.

Source: the constitution, "Definition of Done".
