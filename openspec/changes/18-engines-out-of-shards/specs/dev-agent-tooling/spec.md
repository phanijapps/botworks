# dev-agent-tooling

## MODIFIED Requirements

### Requirement: Reviewer agent is a read-only boundary checker

The `zbot-reviewer` agent SHALL be read-only and SHALL check diffs against the constitution's boundary rules: engine isolation, FSD import direction, dependency graph, contract-first API, and eventbus emission. Engine isolation means: Eino is imported only under `engines/`; no shard imports an engine; an engine's closure is `zbot/zh`, `zbot/shard/*` and itself. The roster files that state the rule (`.pi/agents/zbot-reviewer.md`, `.codex/agents/zbot-reviewer.toml`, `.pi/agents/zbot-backend.md`) SHALL say so, so a reviewer launched from either roster checks the rule as the gate enforces it.

#### Scenario: Boundary-violating diff is reviewed

- **WHEN** `zbot-reviewer` reviews a diff that adds an eino import outside `engines/`
- **THEN** the review reports it as a constitution violation

#### Scenario: Reviewer cannot modify the repository

- **WHEN** `zbot-reviewer` is inspected or launched
- **THEN** its tool permissions allow reading only, with no file-writing or shell tools
