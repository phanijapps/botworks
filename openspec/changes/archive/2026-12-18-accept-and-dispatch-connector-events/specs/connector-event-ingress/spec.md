---
id: openspec.changes.archive.2026-12-18-accept-and-dispatch-connector-events.specs.connector-event-ingress.spec
title: Connector event ingress — spec
type: change
area: openspec
status: archived
summary: Allow a registered local worker to deliver a normalized event to a configured Karta lead agent and recover the event's receipt independently of run admission.
tags: [openspec, connector, wards, providers]
updated: 2026-12-19
---
# Connector event ingress

## Purpose

Allow a registered local worker to deliver a normalized event to a configured Karta lead agent and recover the event's receipt independently of run admission.

## ADDED Requirements

### Requirement: Connection-scoped event intake

The dedicated worker listener SHALL expose `PUT /api/connectors/v1/events/{event_id}` and `GET /api/connectors/v1/events/{event_id}` according to Connector Spec v1. Submission requires a current worker credential and the applicable negotiated event grant. Receipt lookup SHALL be scoped to the authenticated connection.

#### Scenario: Hide another connection's receipt

- **WHEN** a worker looks up an event ID held only by another connection
- **THEN** the worker receives the same `404 not_found` as it would for an unknown event

#### Scenario: Reject malformed or unauthorized submissions

- **WHEN** a worker submits an event with an invalid schema, exceeds the configured byte ceiling, or lacks the applicable negotiated grant
- **THEN** Karta returns the corresponding Connector Spec v1 problem and creates no receipt or dispatch obligation

### Requirement: Durable acceptance and idempotency

Karta SHALL commit the event, resolved origin and route binding, and dispatch obligation before returning `202`. Intake and required reply reservations SHALL respect connection limits. Reuse of a retained event ID SHALL compare validated values as defined in Connector Spec v1.

#### Scenario: The acceptance response is lost

- **WHEN** Karta commits an event and a worker loses the response
- **THEN** lookup returns the receipt after restart
- **AND** an identical submission returns that same event's current receipt with `200`
- **AND** changed input under that ID returns `409 idempotency_conflict` without consuming another slot

#### Scenario: Capacity or storage is unavailable

- **WHEN** a new event cannot reserve required capacity or its acceptance transaction cannot commit
- **THEN** Karta returns `429 backpressure` or `503 unavailable` as applicable
- **AND** no partial acceptance or reservation is visible

#### Scenario: Revocation wins the acceptance race

- **WHEN** the daemon applies a credential revocation or removes a required negotiated grant before a fresh acceptance can commit
- **THEN** the stale request creates no receipt, reservation, or dispatch obligation

#### Scenario: A session reaches its pending limit

- **WHEN** a routed session reaches its local pending limit and the connection still has capacity
- **THEN** a fresh event for the saturated session is refused and another eligible session can accept work
- **AND** a retained receipt can still be looked up

### Requirement: Operator route and session binding

Karta SHALL resolve exactly one eligible enabled route using the authenticated connection and normalized source. It SHALL persist the selected route revision, lead agent, and isolated session binding. Provider event text SHALL be treated as data and SHALL have no authority to select a root agent.

#### Scenario: Route match is missing or ambiguous

- **WHEN** no eligible route matches or multiple eligible routes match
- **THEN** Karta returns `403 route_not_allowed` or `409 ambiguous_route` respectively without accepting the event

#### Scenario: Providers reuse identifiers

- **WHEN** two accounts or independent conversations, threads, or resources reuse provider IDs
- **THEN** their bindings remain independent
- **AND** a `per_sender` binding rejects missing sender identity with `400 invalid_input`

#### Scenario: A route conflicts with an existing session assignment

- **WHEN** a fresh event resolves to an existing session with an incompatible type, lead, or ward
- **THEN** Karta refuses acceptance without creating a receipt or reservation

### Requirement: Recoverable lead-agent dispatch

Karta SHALL dispatch each accepted event through existing keyed goal admission using an identity stable across restart. It SHALL serialize accepted events within each routed session in acceptance order and recheck operator authority before unadmitted work starts. Receipt state SHALL follow the existing keyed run outcome after admission.

#### Scenario: Daemon stops after goal admission

- **WHEN** the keyed run commits before the daemon records the run ID in the connector receipt
- **THEN** recovery reads the existing goal receipt and records its outcome without starting another run
- **AND** an interrupted admitted run remains interrupted

#### Scenario: Route changes before admission

- **WHEN** a route or lead becomes ineligible before queued work starts
- **THEN** the receipt becomes cancelled without a run ID
- **AND** Karta does not redirect the event to a different route or agent

#### Scenario: Two events share a session

- **WHEN** the session's first accepted event runs and a second event becomes ready
- **THEN** the second event remains queued until the session can admit it
- **AND** an event accepted for a different session can proceed independently

#### Scenario: An ID is accepted after receipt retention expires

- **WHEN** Karta newly accepts an event ID whose previous receipt is outside retention
- **THEN** its new durable acceptance has a distinct goal submission identity and cannot recover the older run
