---
id: openspec.changes.optimize-agent-execution-and-context.specs.response-delivery.spec
title: Chat response delivery requirements
type: change
area: openspec
status: active
summary: Reduce waiting before generation and deliver eligible answer text progressively.
tags: [openspec, chat]
updated: 2026-12-25
---
# Spec Delta

## Purpose

Reduce waiting before generation and deliver eligible answer text progressively.

## ADDED Requirements

### Requirement: S10 Quick Chat admission and recovery

Ordinary sends SHALL preserve required retrieval, model choice, skills, attachments and direct streaming without an extra classifier call. Recovery SHALL avoid a second execution after ambiguous acceptance.

#### Scenario: Simple send

- **WHEN** a fake provider answers a plain message in one round
- **THEN** one generation request is issued and the first fragment can reach the client before completion.

#### Scenario: Connection lost after acceptance

- **WHEN** a stream drops after the daemon accepts a message
- **THEN** the client reconciles against authoritative state and never blindly repeats an accepted exchange.

#### Scenario: Concurrent clear or special send

- **WHEN** a clear races with admission or a request contains a skill, attachment or agent command
- **THEN** existing clear invalidation and specialized dispatch guarantees hold without cross-session leakage.

### Requirement: S10A Proportionate recall and research

Ordinary Quick Chat SHALL use sufficient authorized prior evidence for recall, distinguish saved knowledge from fresh verification and limit optional expansion across the entire turn. It SHALL preserve explicit research and selected capabilities without a separate classification request.

#### Scenario: Latest saved finding

- **GIVEN** dated local evidence answers the fictional question “What do you know about the latest Harbor project?” in a prior-session recall context and a search skill is offered
- **WHEN** the person asks that question without requesting fresh verification
- **THEN** the answer includes the correct saved finding, its date and later corrections in at most two model calls with no search skill load, external lookup or shell exploration.

#### Scenario: Missing or stale evidence

- **WHEN** recall is disabled, incomplete or contradictory and no current check was requested
- **THEN** the response identifies uncertainty, asks for necessary clarification or offers to verify, without claiming current coverage or bypassing restrictions.

#### Scenario: Explicit freshness or capability request

- **WHEN** the person asks to check for changes since the saved brief, explicitly selects a skill or routes to an agent
- **THEN** authorized verification or specialized dispatch remains available and unavailable sources are disclosed.

#### Scenario: Many individually small requests

- **WHEN** each round fits the context window but another optional operation would consume the remaining turn allowance including answer reserve
- **THEN** the system records the scope decision, stops optional tool work and allows at most one bounded tool-free final answer, with an explicit incomplete result if the model insists on further calls.

#### Scenario: Usage missing or interrupted

- **WHEN** the provider omits usage, reports cache hits or an accepted stream is interrupted
- **THEN** each attempt is accounted once, estimates stay distinct from reported usage, cached input is included once and recovery does not replay the accepted request.

### Requirement: S11 Progressive agent answers

Eligible agent answers SHALL deliver user-visible content progressively through session-bound events when supported. Private reasoning, partial tool arguments and uncommitted structured surfaces SHALL stay out of answer text. Persisted final state SHALL remain authoritative.

#### Scenario: Incremental provider

- **WHEN** a scripted provider pauses after the first eligible answer fragment
- **THEN** a connected client receives that fragment before completion and later displays one reconciled final answer.

#### Scenario: Fragmented tool intent

- **WHEN** a tool request arrives across chunks, including an incomplete or malformed variant
- **THEN** only a complete validated and authorized call can execute once and incomplete arguments never run.

#### Scenario: Fallback and recovery

- **WHEN** a provider cannot stream, a stream fails mid-answer or a client reconnects after cancellation
- **THEN** completed answers remain available through existing replay, partial content is never promoted to success and no request or tool is repeated by recovery.
