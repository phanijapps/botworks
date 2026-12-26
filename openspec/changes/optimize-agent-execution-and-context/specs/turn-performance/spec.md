---
id: openspec.changes.optimize-agent-execution-and-context.specs.turn-performance.spec
title: Turn performance requirements
type: change
area: openspec
status: active
summary: Measure latency and token use across comparable Quick Chat and agent workloads.
tags: [openspec, chat]
updated: 2026-12-25
---
# Spec Delta

## Purpose

Measure latency and token use across comparable Quick Chat and agent workloads.

## ADDED Requirements

### Requirement: S01 Comparable phase measurements

The system SHALL correlate each turn, execution, round and tool call using opaque identifiers and monotonic elapsed times. It SHALL distinguish direct and agent-backed chat, recorded usage and estimates, and unavailable values and zero. Diagnostics SHALL remain local and exclude message bodies, paths, commands, credentials, raw errors and tool arguments or results.

#### Scenario: Concurrent successful and interrupted turns

- **WHEN** two sessions overlap and one is cancelled during a tool
- **THEN** each has one distinct terminal outcome and the interrupted phase records elapsed time without reporting success.

#### Scenario: Provider reports no cache usage or stream

- **WHEN** a non-streaming provider completes without cache counters
- **THEN** the first-delta and cached-token fields are unavailable and completion remains measurable.

#### Scenario: Sensitive fixture data

- **WHEN** a prompt, command, tool error and provider response contain unique secret markers
- **THEN** none appears in performance records and observation adds no per-token database writes.

### Requirement: S10B Quick Chat usage scopes

Quick Chat SHALL show separately labelled last-response, current-conversation and historical input and output usage. The duration beside an answer SHALL describe the same exchange. Clearing messages SHALL preserve aggregate historical accounting without retaining cleared message bodies for this feature.

#### Scenario: One question following a clear

- **GIVEN** historical usage of 1,446,168 input and 63,236 output tokens at the last clear
- **WHEN** one exchange uses 83,855 input including 51,712 cached and 5,218 output across eight calls
- **THEN** both last response and current conversation show 83,855 input and 5,218 output, historical usage shows 1,530,023 input and 68,454 output, and any uncached breakdown shows 32,143 input.

#### Scenario: Reload and partial transcript

- **WHEN** another response completes and only a page of messages is loaded after restart or reconnect
- **THEN** last response changes to the new turn, both aggregate totals include it exactly once and no other session contributes.

#### Scenario: Rejected and successful clear

- **WHEN** a busy clear fails and an idle clear later succeeds
- **THEN** the failure leaves all values intact, success removes last-response figures and resets the current conversation to zero, and delayed pre-clear responses cannot restore stale values.

#### Scenario: Failure and incomplete accounting

- **WHEN** a follow-up fails or is cancelled with partial usage, or legacy data lacks a reliable split
- **THEN** the last successful answer keeps its own duration and usage, known spending is counted once, incomplete totals are marked and absent cache data is distinguishable from reported zero.

### Requirement: S12 Comparable release evidence

The benchmark suite SHALL compare identical synthetic workloads across revisions, report end-to-end and per-phase distributions, and include failed tasks, cancellations, retries and compaction costs.

#### Scenario: Shorter prompt increases total work

- **WHEN** an optimized run uses fewer final prompt tokens but repeats tools or loses a required fact
- **THEN** the report shows cumulative cost and flags the regression even if the final request shrank.

#### Scenario: Different benchmark conditions

- **WHEN** fixture version, workload, model behavior or cache conditions differ
- **THEN** results are separated and no matched improvement is claimed.
