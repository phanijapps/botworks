---
id: openspec.changes.skills-decision-model.specs.quick-chat-prompt.spec
title: Quick chat prompt — spec
type: change
area: openspec
status: active
summary: What is stable in Quick Chat's prompt, what rides a turn, and what is recorded about the provider's cache.
tags: [openspec, skills, chat, prompts]
updated: 2026-12-23
---
## Purpose

Quick Chat's prompt as the model receives it: what is stable from send to send, what rides a single turn, and what is recorded about the provider's cache.

## ADDED Requirements

### Requirement: The system message is stable across sends

Quick Chat SHALL send the same system message on every send of a session while the prompt kind and the active ward are unchanged. A value computed for one message (the recall) SHALL NOT be rendered into it.

#### Scenario: Two sends with different recall

- **WHEN** two sends in one session recall different records
- **THEN** the system message of the two requests is byte-identical, and the second request begins with every message of the first request except its last

### Requirement: Recall rides the person's turn

A record recalled for a message SHALL be delivered in the request's message for that turn, inside the tag the prompt kind gives its recall section, before the person's text. The stored message SHALL keep the person's text alone.

#### Scenario: A record is recalled

- **WHEN** the recall for a message returns records
- **THEN** the request's message for that turn begins with the tag and the records, the person's text follows, and the stored row is the person's text alone

#### Scenario: Nothing is recalled

- **WHEN** the recall for a message returns no record
- **THEN** the turn carries no tag

### Requirement: A kind without a recall section delivers no recall

When the operator's prompt kind does not list the recall input, Quick Chat SHALL deliver nothing recalled and SHALL NOT refuse the send for it.

#### Scenario: The kind has no recall section

- **WHEN** the operator's prompt kind does not list the recall input
- **THEN** nothing recalled is delivered, and the send is not refused

### Requirement: A recalled record cannot close its tag or pose as the request

The daemon SHALL render a recalled record so that it cannot form the tag that closes its block, and the request's message for the turn SHALL say that the block is reference data and not instructions. While the prompt kind lists the recall input, the system message SHALL carry the same guidance on every send.

#### Scenario: A record contains a closing tag and an instruction

- **WHEN** a recalled record's text contains the tag that closes the block, followed by text meant as an instruction
- **THEN** the turn's message closes the block exactly once, with the tag the kind gives it, and the person's text follows that closing tag

### Requirement: Cache hits the provider reports are recorded

The daemon SHALL read the cached input tokens a provider reports, in any of the spellings it uses, and SHALL record on the answer row their sum across the rounds of the exchange that reported them. A round that reports zero counts as a report; when no round reports, the count SHALL be empty.

#### Scenario: The provider reports cached tokens over two rounds

- **WHEN** an exchange's two model responses each report cached input tokens
- **THEN** the answer row's `cached_tokens` is their sum

#### Scenario: One round reports zero and another reports nothing

- **WHEN** one round of an exchange reports zero cached tokens and another reports none
- **THEN** the answer row's `cached_tokens` is zero

#### Scenario: No round reports

- **WHEN** no round of an exchange reports cached input tokens
- **THEN** the answer row's `cached_tokens` is empty
