---
id: openspec.specs.connector-reply-delivery.spec
title: connector-reply-delivery Specification
type: spec
area: openspec
status: active
summary: Deliver an eligible final agent response through a fenced connector job to the original provider destination.
tags: [openspec, connector, providers, frontend]
updated: 2026-12-19
---
# connector-reply-delivery Specification

## Purpose

Deliver an eligible final agent response through a fenced connector job to the original provider destination.

## Requirements


### Requirement: A reply uses its immutable origin

Karta SHALL persist at most one reply job for an eligible final keyed root answer. The destination SHALL come from the accepted message source and original message identifier. Resource events and denied or missing replies SHALL release the unused reservation.

#### Scenario: Admit a same-origin reply

- **WHEN** the keyed run settles with an eligible text answer and the route permits delivery
- **THEN** the event receipt links to one durable job carrying the original conversation, thread when present, and message ID
- **AND** both records survive restart

### Requirement: Job operations fence external effects

The dedicated worker listener SHALL implement job lookup, claim, begin, result, and reconciliation according to Connector Spec v1. The ledger SHALL fence operations by scope, original credential, mode, attempt, token and expiry, and replay committed acknowledgements for identical reports within retention.

#### Scenario: Provider delivery succeeds

- **WHEN** an authorized worker receives a successful begin acknowledgment and reports a successful provider send
- **THEN** the job becomes succeeded and the same result can be recovered after restart
- **AND** a changed retained report conflicts

### Requirement: Uncertain outcomes require evidence

A begun lease without a result SHALL become unknown when it expires. Reconciliation SHALL require operator-approved provider evidence to confirm an effect or prove a fenced attempt cannot send. Retry eligibility SHALL respect the execution attempt limit.

#### Scenario: The provider commits before the worker stops

- **WHEN** a worker disappears after the provider commits a send and the daemon restarts
- **THEN** an execution claim cannot obtain the unknown job
- **AND** verified provider evidence settles the original attempt with one total provider effect

#### Scenario: The provider lookup is inconclusive

- **WHEN** reconciliation cannot prove a committed effect or permanently sealed attempt
- **THEN** the job remains unknown and cannot be sent again
