# Spec Delta

## MODIFIED Requirements

### Requirement: Frontend development and static build

The repository SHALL provide documented frontend install and development
commands, `task dev`, and `task check:frontend`, all under `agent-jk/ui/`
(the product's UI). Development SHALL use
port 9245 unless `WAILS_VITE_PORT` overrides it, and fail if that port is
occupied. Frontend checks SHALL include type/component validation and a
production SPA build into `agent-jk/ui/dist` without requiring the daemon;
`task build:ui` is that build alone, and the product binary embeds its
output (`task build:agent-jk`, `-tags embedui`). The build SHALL run on
Vite's Rust toolchain (Rolldown, Oxc, Lightning CSS) with no esbuild or
Rollup in the tree, and `task check:frontend` SHALL also check the built
bundle's size against its recorded budget (`ui-toolchain`).

#### Scenario: Start the frontend

- **WHEN** dependencies are installed and `task dev` runs without a daemon
- **THEN** the shell is served on the configured strict port

#### Scenario: Validate and build

- **WHEN** `task check:frontend` runs
- **THEN** TypeScript and Svelte validation and the static production build pass or return a nonzero failure

#### Scenario: Codegen with the UI present

- **WHEN** `task codegen` runs
- **THEN** the TypeScript schema regenerates into `agent-jk/ui/src/shared/api/schema.d.ts` from `contracts/openapi.yaml`, and the drift gate hashes it there

#### Scenario: The bundle is checked, not only built

- **WHEN** `task check:frontend` runs and the built bundle exceeds its size budget
- **THEN** the task fails naming the asset and its size

### Requirement: Frontend interaction tests and verification integration

The repository SHALL provide `task test:frontend` for deterministic shell interaction tests without live provider or daemon calls. The interaction tests SHALL fail any test in whose page an uncaught exception was raised, whatever that test's own assertions said. `task verify` SHALL include frontend checks and tests alongside existing contract, backend lint, test, and build checks. Documentation SHALL describe required frontend test tooling.

#### Scenario: Full repository verification
- **WHEN** `task verify` runs after installing documented prerequisites
- **THEN** it executes the gates, codegen + drift check, lint, every module's tests (zh, shards, daemon, agent-jk), both conformance runs, the CLI tests, UI validation, production build, and interaction tests and fails if any fails

#### Scenario: Generated client stays contract-derived
- **WHEN** `task codegen` runs twice with the frontend scaffold present and the local contract unchanged
- **THEN** it generates the frontend schema only from `contracts/openapi.yaml` and the second run produces no generated-file changes

#### Scenario: A passing test with a broken page fails
- **WHEN** an interaction test's assertions pass but its page raised an uncaught exception
- **THEN** `task test:frontend` fails that test with the exception's message
