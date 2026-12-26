# dev-agent-tooling

## MODIFIED Requirements

### Requirement: Reviewer agent is a read-only boundary checker

The `zbot-reviewer` agent SHALL be read-only and SHALL check diffs against the constitution's boundary rules: engine isolation, FSD import direction, dependency graph, contract-first API, and eventbus emission.

#### Scenario: Boundary-violating diff is reviewed

- **WHEN** `zbot-reviewer` reviews a diff that adds an eino import outside `shards/engine/eino/`
- **THEN** the review reports it as a constitution violation

#### Scenario: Reviewer cannot modify the repository

- **WHEN** `zbot-reviewer` is inspected or launched
- **THEN** its tool permissions allow reading only, with no file-writing or shell tools
