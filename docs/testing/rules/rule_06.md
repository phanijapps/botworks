---
id: docs.testing.rules.rule_06
title: Every guard test fails on its plant
type: rule
area: testing
status: active
summary: A new test proves itself by failing: reintroduce the defect, watch it fail, restore. A guard that has never failed is a hope.
tags: [testing, rules]
updated: 2026-12-23
rule_id: "testing.1"
---
# Every guard test fails on its plant

A new test proves itself by failing: **reintroduce the defect, watch the test fail, restore.** A guard that has never failed is a hope. The same holds for every gate: a gate's own enforcement is itself planted — `task gates`, `task hygiene` and `task docs:check` each plant a defect and assert the check sees it.

A positive control is not optional where a check could pass by measuring nothing: a fake that agrees with the code proves nothing, and a measurement that cannot run is a failure, never an empty pass.

Established by the operator's direction during the knowledge-graph work (2026-12-21), when a guard that had never been planted let a broken theme guard and a false coverage claim survive a week of green verifies.
