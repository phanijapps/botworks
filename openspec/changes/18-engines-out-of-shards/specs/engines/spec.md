# engines

## Purpose

Engines are replaceable units behind one protocol. They are not capabilities
and do not live among the shards: each engine is its own module under
`engines/`, may import the agent framework that no other code may import,
depends on the kernel and the capability shards and on nothing else of
Karta, and is mounted by the composition root behind `zh/domain.AgentEngine`.
The inner workings of two engines may differ; the protocol may not.

## ADDED Requirements

### Requirement: Engines live under engines, one module each

Every engine SHALL be a Go module under `engines/` (`zbot/engine/<name>`),
listed in the workspace, building and testing standalone (`GOWORK=off`).
No engine SHALL live under `shards/`.

#### Scenario: The first engine, moved

- **WHEN** the change lands
- **THEN** `engines/eino` is the module `zbot/engine/eino`, `shards/engine/eino`
  does not exist, and the engine's whole test suite passes unchanged

### Requirement: Only engines import the agent framework

Files under `engines/` SHALL be the only code that imports CloudWeGo Eino.
No Eino type SHALL appear in `zh/domain`. The boundary gate SHALL fail for
an Eino import anywhere else.

#### Scenario: The gate admits engines and nothing more

- **WHEN** a file outside `engines/` imports Eino
- **THEN** `task gates` fails naming that file, and passes once it is removed

### Requirement: An engine depends on the kernel, the shards and itself only

An engine module's dependency closure SHALL contain `zbot/zh`,
`zbot/shard/*` and its own module path, and nothing else under `zbot/` —
never the daemon, the product, or another engine. The boundary gate SHALL
run every engine standalone and SHALL fail on any other `zbot/` dependency.

#### Scenario: The engine's closure is clean

- **WHEN** `go list -deps -test ./...` is inspected for an engine module,
  standalone
- **THEN** every `zbot/` path is under `zbot/zh/`, `zbot/shard/` or the
  engine's own module

### Requirement: No shard imports an engine

No package under `shards/` or `zh/` SHALL import an engine (`zbot/engine/…`),
directly or through an intermediary. The shard boundary gate SHALL fail on
such a dependency.

#### Scenario: The shards are free of engines

- **WHEN** any shard's dependency closure is inspected
- **THEN** it names no `zbot/engine/` path

### Requirement: The composer mounts engines behind the seam

The composition root (`daemon/boot`) SHALL be the only code outside
`engines/` that names an engine's concrete type. The plate's engine slot —
consumed by the intent and recovery pieces — SHALL be typed
`domain.AgentEngine`, so an engine is mounted by publishing it on the slot,
not by being named in a shard.

#### Scenario: The consumer pieces know the seam, not the engine

- **WHEN** the intent and recovery pieces are compiled
- **THEN** they reference `domain.AgentEngine` and no engine package

### Requirement: Moving an engine changes no behaviour

An engine moved under `engines/` SHALL keep its source and tests unchanged
except for the import path, the module path and the slot type. Its whole
test suite SHALL pass with the same packages and no failure after the move.

#### Scenario: The suite before and after

- **WHEN** the engine's suite ran on `main` the day of the move and runs
  again on the branch, both with `-race`
- **THEN** the same packages report `ok` and no test fails in either run
