# agent-conventions

## REMOVED Requirements

### Requirement: Backend constitution file

The donor's `backend/AGENTS.md` — its dependency graph, its zone rules —
governed a tree that no longer exists. The rules that still apply (engine
isolation, channel-agnostic core, the purity boundary) are the root
constitution's and `go-rules.md`'s, enforced by `scripts/gates.sh` over the
one tree. Removed with the tree it governed.

### Requirement: Backend dependency graph rule

It required "the backend constitution" to state a dependency graph. That constitution was removed with the tree it governed (10); the graph that still applies is the root `AGENTS.md` Repository Map (zh → shards → daemon → product), enforced mechanically by `scripts/gates.sh` rules 6.1–6.4 — a hand-stated graph is no longer the authority.

## MODIFIED Requirements

### Requirement: Frontend constitution file

The repository SHALL provide `agent-jk/ui/AGENTS.md` (the product's UI;
there is no top-level UI directory) stating: Svelte 5 runes only (no legacy `$:` or `export let`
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
