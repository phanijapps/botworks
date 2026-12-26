# agent-jk Specification

## Purpose

The product — Karta: the ward vault (documented knowledge the user owns), the ward tools the chat plane uses, the embedded web UI and the terminal client, over the daemon recipe. Nothing imports it.

## Requirements

### Requirement: The product is the seam's implementation

`agent-jk/` (module `zbot/agent-jk`) SHALL provide the vault
(`*wards.Vault` satisfying `domain.WardVault`), the per-session host
(`*wardtools.Host` satisfying `domain.WardHost`), and the provider that
binds them (`domain.WardProvider` — a small type in the main package:
`Vault.NewHost` would import the host package, which imports the vault),
each asserted at compile time. It SHALL use the ward API's
types from `zh/domain` (`WardInfo`, `WardDetail`, `Node`, `Finding`) — not
copies. Nothing below the product may import it (rule 6.3).

#### Scenario: Compile-time satisfaction

- **WHEN** `agent-jk/wards`, `agent-jk/wardtools` and the main package
  are built
- **THEN** `var _ domain.WardVault = (*Vault)(nil)` (wards),
  `var _ domain.WardHost = (*Host)(nil)` (wardtools) and
  `var _ domain.WardProvider = wardProvider{}` (main) hold

#### Scenario: Nothing imports the product

- **WHEN** the full `-test` closures of zh, every shard and the daemon
  are listed
- **THEN** no `zbot/agent-jk` path appears

### Requirement: The recipe is one library; products are thin mains

The composition recipe SHALL live in `daemon/boot` as
`boot.Run(ctx, Config{Home, Wards, UI})`, where `Wards` is a FACTORY the
recipe calls with its context, the resolved home and the loaded config
(the vault root is a config key) — nil = no ward seams bound. `daemon/cmd/zbotd` SHALL call it
with no ward provider; `agent-jk`'s `main` SHALL call it with the vault.
Every ward seam the harness has — the engine's `"wards"` slot, the
server's vault (and so the ward routes), the chat plane's ward host and
guarded tools, restart recovery, eviction, the staged-deletion recovery —
SHALL be wired iff a provider is given.

#### Scenario: Two binaries, one recipe

- **WHEN** `daemon/cmd/zbotd/main.go` and `agent-jk/main.go` are read
- **THEN** each is a thin call into `daemon/boot` and contains no
  composition of its own

### Requirement: With the vault bound, every scenario runs

The client conformance suite SHALL be able to drive the PRODUCT binary
(`ZBOT_CONFORMANCE_TARGET=product`): the two vault scenarios SHALL run and
pass, and `wards.unwired` SHALL skip with the recorded reason. The
daemon's own suite (no vault) SHALL stay as 07 left it — the inverse.

#### Scenario: All scenarios against the product binary

- **WHEN** `ZBOT_CONFORMANCE_TARGET=product ZBOT_CONFORMANCE=1 go test
  -race ./apiconformance/` runs in `daemon/`
- **THEN** `TestScenarios/wards.list` and
  `TestScenarios/session.warden-marker` PASS (not skipped),
  `TestScenarios/wards.unwired` SKIPs, and the suite is ok

#### Scenario: The daemon alone still holds

- **WHEN** the suite runs against `daemon/cmd/zbotd` (the default target)
- **THEN** it is exactly as 07 left it: 20 pass, the 2 vault scenarios
  skip, `wards.unwired` passes

### Requirement: The allowlist reaches its floor

With the chat ward plane wired by the product,
`modelrouting.NewWardGuard` SHALL be reachable. The workspace-measured
`deadcode` over zh, every shard, the daemon and the product SHALL report
exactly the dispatch-only names deadcode cannot see through, and the
allowlist SHALL list exactly those — measured, not predicted: one
(`readFileTool.Def`; `wardGuard.Def` became reachable too).

#### Scenario: The floor, measured

- **WHEN** `deadcode -test` runs from the workspace root over every
  module and the donor's root
- **THEN** the rebuilt tree's unreachable names are exactly
  `readFileTool.Def`, and `newtree_allow` matches

### Requirement: The vault honours the storage rule

The ward vault root SHALL default to the OS-aware `~/Documents/wards`,
overridable by `wards.vault_root` (absolute paths only), and the resolver
SHALL reject roots inside `~/.zbot` — wards are user-owned knowledge, not
daemon state (constitution rule 1). No credential value SHALL be written
under the home or the vault.

#### Scenario: A root inside the home is refused

- **WHEN** `wards.vault_root` points inside `~/.zbot`
- **THEN** startup fails naming the key and the reason
