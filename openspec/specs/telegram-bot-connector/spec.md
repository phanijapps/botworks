---
id: openspec.specs.telegram-bot-connector.spec
title: telegram-bot-connector Specification
type: spec
area: openspec
status: active
summary: Prove inbound Telegram text and same-origin replies using the simulated Bot API, with explicit authorization required for live trials.
tags: [openspec, connector, hooks, providers]
updated: 2026-12-19
---
# telegram-bot-connector Specification

## Purpose

Prove inbound Telegram text and same-origin replies using the simulated Bot API, with explicit authorization required for live trials.

## Requirements


### Requirement: Verify and scope a Telegram bot

The Telegram worker SHALL verify the configured bot's identity and use its connection-scoped worker credential. Setup and diagnostics SHALL redact the bot token. Telegram mode and source allowlists SHALL constrain polling.

#### Scenario: An existing webhook is registered

- **WHEN** the worker discovers that the bot has an active webhook
- **THEN** polling stays inactive and status reports the conflict
- **AND** Karta leaves the webhook and pending updates intact

### Requirement: Route inbound Telegram text

The worker SHALL normalize allowed Telegram text with stable bot-scoped update identity and lossless original chat, topic and message identifiers. It SHALL advance the poll offset only after acceptance is confirmed or an explicit terminal disposition is recorded.

#### Scenario: A Telegram update triggers its configured lead

- **WHEN** an allowlisted chat sends a supported text message
- **THEN** Karta accepts one `message.received` event and starts its configured lead
- **AND** provider redelivery retains one acceptance and one keyed run

#### Scenario: Intake acknowledgment is lost

- **WHEN** the worker cannot confirm a Telegram update's acceptance after receipt lookup
- **THEN** polling pauses before acknowledging that update or later updates
- **AND** no automatic resubmission takes place

### Requirement: Reply only to the original Telegram destination

An eligible final answer SHALL create a same-origin reply job. The worker SHALL begin its execute lease before attempting a single plain-text Telegram send. It SHALL use the original chat, topic when present, and message ID.

#### Scenario: The Telegram send response is lost

- **WHEN** Telegram may have delivered the reply but the worker cannot confirm the outcome
- **THEN** Karta keeps the job unknown
- **AND** recovery neither silently changes the destination nor repeats the send
