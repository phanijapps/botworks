# shard-tools Specification

## Purpose

Tools as a shard: a provider of the model-facing tool contract, mounted
on the plate, importing only the harness's contracts.

## Requirements

### Requirement: A shard imports zh and itself only

`shards/tools` SHALL import `zbot/zh` packages, itself, the standard
library and third-party packages — never another shard and never
`agent-jk`. The rule SHALL be checked on the full dependency closure.

#### Scenario: The closure is clean

- **WHEN** `go list -deps ./shards/tools/...` is inspected
- **THEN** every `zbot/` path is under `zbot/zh/` or `zbot/shard/tools/`

### Requirement: Tools arrive on a slot

The shard SHALL publish a `domain.Provider` on the `"tools"` slot when
activated. A consumer (the engine, later) SHALL be able to obtain the
tools through the slot without importing the shard.

#### Scenario: A consumer gets tools with zero imports of the shard

- **WHEN** a test piece declares `Needs` the tools slot and the shard is mounted
- **THEN** the piece activates and `view.Value(tools).Tools()` returns
  the built-in tool set

### Requirement: Provider composition is the shard's job

The shard SHALL compose its providers (core, MCP when configured) into
the one it publishes. A disabled or unconfigured sub-provider SHALL
not prevent activation; it contributes no tools.

#### Scenario: No MCP configured still activates

- **WHEN** the shard is mounted with no MCP manifests
- **THEN** it activates and publishes the core tools only
