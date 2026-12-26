# composition-root

## ADDED Requirements

### Requirement: The recipe mounts the engine the build selects

The composition recipe (`daemon/boot`) SHALL mount the engine the build
selects from ONE wiring file per engine, chosen by a Go build tag: the
default build mounts `eino`, the `einohand` build mounts `einohand`, each
on the plate's `domain.AgentEngine` slot. The shared recipe SHALL name no
engine's concrete type; every engine-typed line SHALL live in files that
only that engine's build compiles (its wiring file and the files tagged
with it). The headless daemon and the product SHALL both come
in the two flavours, and the gates, lint, tests and the conformance suite
SHALL run under both tags.

#### Scenario: Two products, one recipe

- **WHEN** `task build:agent-jk` and `task build:agent-jk-hand` run
- **THEN** two product binaries exist, each carrying exactly one engine,
  built from the same recipe

#### Scenario: The shared recipe names no engine

- **WHEN** the files of `daemon/boot` that both builds compile — the
  untagged ones — are searched for an engine package's name
- **THEN** nothing is found

#### Scenario: Both builds are measured

- **WHEN** `task verify` runs
- **THEN** gates, lint and tests have run under both tags and the
  conformance suite has passed against both product binaries
