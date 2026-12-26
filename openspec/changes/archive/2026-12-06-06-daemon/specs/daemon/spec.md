# daemon

The daemon: the contract's HTTP/SSE surface, as a third kind of unit.

## ADDED Requirements

### Requirement: The daemon is a composer above zh and shards

The daemon SHALL be its own module `zbot/daemon` at `daemon/`, implementing
the handlers generated from `contracts/openapi.yaml` (chi + oapi-codegen).
It MAY import `zbot/zh` and `zbot/shard/*` and third-party libraries; it
SHALL NOT be imported by anything except a product's `main` (rule 6.4).
It SHALL NOT live in `zh/` (third-party) or in `shards/` (it names the
kernel and the engine concretely).

#### Scenario: Nothing below the daemon depends on it

- **WHEN** `go list -deps -test` is run over every package in `zh/` and
  `shards/`
- **THEN** no `zbot/daemon` import path appears

#### Scenario: The daemon imports only zh, shards and third-party

- **WHEN** `go list -deps -test ./...` is run in `daemon/`
- **THEN** every `zbot/` path is under `zbot/zh`, `zbot/shard/` or
  `zbot/daemon`; nothing under `zbot/backend/` or `zbot/agent-jk/` appears

### Requirement: Ward routes are mounted only when a vault is bound

The ward routes (`/api/wards`, `/api/wards/{name}`,
`/api/wards/{name}/warden`, `/api/sessions/{sessionId}/leave-ward`) SHALL
remain in `contracts/openapi.yaml` and SHALL be mounted by the daemon only
when a `domain.WardVault` is bound. With none bound the routes SHALL be
absent from the router (404), never 500 or a stub.

#### Scenario: A product without wards advertises no ward routes

- **WHEN** the daemon's router is built with a nil `WardVault`
- **THEN** `GET /api/wards` is 404 and `chi.Walk` finds no `/api/wards`
  pattern

#### Scenario: A product with wards gets the routes

- **WHEN** the router is built with the reference `WardVault`
- **THEN** `GET /api/wards` answers 200 with the vault's roster

### Requirement: MCP is part of the tools shard; the probe lives with the daemon

There SHALL be no `mcp-bridge` shard. The MCP provider path lives in
`shards/tools/mcp` (03); the MCP **probe** lives in `daemon/`, copied with
its only caller.

#### Scenario: The probe arrives with the daemon

- **WHEN** the daemon's MCP config handlers are copied
- **THEN** the probe is copied into `daemon/` and `shards/` contains no
  `mcp-bridge` directory

### Requirement: zh grows only in domain, only by what the daemon names

The daemon SHALL reach the kernel and the engine through their concrete
packages in the shards. `zh/` SHALL change in `zh/domain/` alone, and only
by declarations the daemon's copied code names (the ward API's shapes and
the vault methods the handlers call; the MCP probe contract). zh SHALL
stay four packages, stdlib-only, every package purity-tested.

#### Scenario: zh before and after

- **WHEN** the daemon is built
- **THEN** `git diff --name-only main -- zh/` lists only `zh/domain/*`;
  `zh/go.mod` has no third-party `require`; `go test -run TestPurity
  ./...` passes in zh

## REMOVED Requirements

(none — the goal doc's `zh/server`, `mcp-bridge` and zhd lines are
corrected in `docs/architecture/goal-repository-layout.md` as task 0 of
this change; no main spec currently encodes them)
