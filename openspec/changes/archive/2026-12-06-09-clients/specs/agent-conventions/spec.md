# agent-conventions

## MODIFIED Requirements

### Requirement: Frontend constitution file

The repository SHALL provide `agent-jk/ui/AGENTS.md` (the product's UI —
`frontend/` retired into the product in 09; there is no top-level
`frontend/`) stating: Svelte 5 runes only (no legacy `$:` or `export let`
syntax); FSD import direction `app` → `features` → `entities` → `shared`
with no cross-feature imports; and API access only through the generated
client.

#### Scenario: Agent works inside frontend/

- **WHEN** a coding agent's task touches files under `agent-jk/ui/`
- **THEN** `agent-jk/ui/AGENTS.md` is loaded and its scope rules apply in addition to the root constitution

#### Scenario: Frontend change uses legacy syntax

- **WHEN** a proposed frontend change introduces Svelte 4 reactive syntax (`$:` or `export let`)
- **THEN** the frontend constitution identifies it as a violation

#### Scenario: Cross-feature import

- **WHEN** a proposed frontend change imports one feature from another feature
- **THEN** the frontend constitution identifies it as a violation of the FSD import rules

#### Scenario: Hand-rolled API call

- **WHEN** a proposed frontend change calls the daemon API outside the generated client
- **THEN** the frontend constitution identifies it as a violation
