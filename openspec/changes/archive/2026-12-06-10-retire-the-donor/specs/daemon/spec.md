# daemon

## MODIFIED Requirements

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
  `zbot/daemon`; nothing under `zbot/agent-jk/` appears (no `zbot/backend`
  module exists since 10)
