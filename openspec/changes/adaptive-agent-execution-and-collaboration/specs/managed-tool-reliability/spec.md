---
id: openspec.changes.adaptive-agent-execution-and-collaboration.specs.managed-tool-reliability.spec
title: Managed tool reliability requirements
type: change
area: openspec
status: active
summary: Help agents correct unsupported command forms and card payloads without repeating actions.
tags: [openspec, chat]
updated: 2026-12-25
---
# Spec Delta

## Purpose

Help agents correct unsupported command forms and card payloads without repeating actions.

## ADDED Requirements

### Requirement: A19 Actionable validation

Managed tools SHALL expose valid supported forms, reject malformed inputs before effects and provide concise authorized recovery guidance without implicit retries or shell fallback.

#### Scenario: Unsupported operator

- **WHEN** a managed command contains unquoted redirection or command chaining outside its grammar
- **THEN** the refusal identifies the invalid form and a supported alternative with zero shell fallback or mutation.

#### Scenario: Valid quoted input

- **WHEN** a supported argument contains quoted punctuation or an ordinary authorized shell command uses its native grammar
- **THEN** the valid command retains existing parsing, authorization and execution semantics.

#### Scenario: Invalid result card

- **WHEN** a card contains an unsupported field and a corrected payload follows
- **THEN** the first attempt identifies the field without publishing and only the valid authorized attempt can publish once.

#### Scenario: Denied operation

- **WHEN** a hook or scope denies the requested operation
- **THEN** the denial is observable, grants no additional capability information and cannot be bypassed through corrective guidance.
