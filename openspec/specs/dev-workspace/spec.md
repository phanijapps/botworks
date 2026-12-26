# dev-workspace Specification

## Purpose

The buildable Go workspace and unified task runner that every z-Bot change develops and verifies against, from a clean checkout.

## Requirements

### Requirement: Task runner entrypoints

The repository SHALL provide a `Taskfile.yml` with `build`, `test`, `lint`, `fmt`, and `codegen` tasks mapping to the underlying Go toolchain and contract pipeline.

#### Scenario: Task commands run the toolchain

- **WHEN** `task build`, `task test`, `task lint`, or `task fmt` runs from the repository root
- **THEN** it executes the corresponding Go toolchain command over every module of the one tree (zh, each shard, daemon, agent-jk) and reports its result

#### Scenario: Unknown task fails loudly

- **WHEN** a task name not defined in the Taskfile is invoked
- **THEN** the task runner reports the available tasks instead of silently succeeding

### Requirement: Codegen derives from the contract

The `codegen` task SHALL validate `contracts/openapi.yaml` and regenerate client bindings from it; it SHALL be idempotent and SHALL succeed on a fresh clone before any `pnpm install` (the TypeScript client is generated with `npx --yes openapi-typescript` into `agent-jk/ui/src/shared/api/`).

#### Scenario: Codegen is idempotent

- **WHEN** `task codegen` runs twice in a row with no contract change
- **THEN** the second run produces no diff in generated output

#### Scenario: Frontend absent

- **WHEN** `task codegen` runs before `agent-jk/ui/node_modules` exists
- **THEN** the task succeeds: contract validation, the Go server types, the Go client and the TypeScript client are all regenerated

### Requirement: Frontend development and static build

The repository SHALL provide documented frontend install and development
commands, `task dev`, and `task check:frontend`, all under `agent-jk/ui/`
(the product's UI). Development SHALL use
port 9245 unless `WAILS_VITE_PORT` overrides it, and fail if that port is
occupied. Frontend checks SHALL include type/component validation and a
production SPA build into `agent-jk/ui/dist` without requiring the daemon;
`task build:ui` is that build alone, and the product binary embeds its
output (`task build:agent-jk`, `-tags embedui`).

#### Scenario: Start the frontend

- **WHEN** dependencies are installed and `task dev` runs without a daemon
- **THEN** the shell is served on the configured strict port

#### Scenario: Validate and build

- **WHEN** `task check:frontend` runs
- **THEN** TypeScript and Svelte validation and the static production build pass or return a nonzero failure

#### Scenario: Codegen with the UI present

- **WHEN** `task codegen` runs
- **THEN** the TypeScript schema regenerates into `agent-jk/ui/src/shared/api/schema.d.ts` from `contracts/openapi.yaml`, and the drift gate hashes it there

### Requirement: Frontend interaction tests and verification integration

The repository SHALL provide `task test:frontend` for deterministic shell interaction tests without live provider or daemon calls. `task verify` SHALL include frontend checks and tests alongside existing contract, backend lint, test, and build checks. Documentation SHALL describe required frontend test tooling.

#### Scenario: Full repository verification
- **WHEN** `task verify` runs after installing documented prerequisites
- **THEN** it executes the gates, codegen + drift check, lint, every module's tests (zh, shards, daemon, agent-jk), both conformance runs, the CLI tests, UI validation, production build, and interaction tests and fails if any fails

#### Scenario: Generated client stays contract-derived
- **WHEN** `task codegen` runs twice with the frontend scaffold present and the local contract unchanged
- **THEN** it generates the frontend schema only from `contracts/openapi.yaml` and the second run produces no generated-file changes

### Requirement: One-tree buildable workspace

The repository SHALL provide a `go.work` workspace (Go 1.26+ toolchain) linking the `zh/`, `shards/*`, `daemon/` and `agent-jk/` modules (and the vendored `third_party/go-ladybug` once `task setup:alaya` has run), and `go build ./...` SHALL succeed from every module directory with no donor module present. The window (`desktop/`) SHALL build standalone like every binary and SHALL NOT be a workspace member: its Wails v3.1.0 dependency graph, merged into the workspace, selects a `charmbracelet/x/ansi` → `clipperhouse/displaywidth` pair that does not type-check on the project toolchain, and that broke the cross-module deadcode run for every other module the day it joined (11, measured). `go.work` records the reason beside its `use` list.

#### Scenario: Clean checkout builds

- **WHEN** a clean checkout is opened, `task setup:alaya` has vendored the driver, and `go build ./...` runs from `zh/`, each `shards/*`, `daemon/`, `agent-jk/`, and from `desktop/` with `GOWORK=off` (the go command refuses a module outside the workspace otherwise)
- **THEN** every build succeeds; `zh/` resolves only stdlib; `desktop/` resolves its replaces standalone (`GOWORK=off`, `-tags gtk3` on Linux)

#### Scenario: Every module is a workspace member, and no donor is

- **WHEN** the workspace is inspected
- **THEN** `go.work` lists each of them as a `use` directive except the window (the recorded exception above), no nonexistent module directories, and no `backend/`
