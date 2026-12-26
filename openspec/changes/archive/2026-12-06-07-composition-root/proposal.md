# Proposal

## Why

The new tree has a harness, three shards and a daemon library — and no
binary. Nothing boots. Fourteen exported names sit in the deadcode
allowlist on the promise that "the composition root will call them"; the
client conformance suite — the definition of "same behavior" — still
drives the donor's binary. This change is where all of that lands: the
daemon's headless `main`, the generated Go client beside it, and
`apiconformance` driving the REAL new binary through that client. After
it, the new tree can be run, and the donor's days are numbered by a
measurable fact (the suite) rather than a hope.

## What Changes

- **`daemon/cmd/zbotd`** — the composition root: the donor's
  `backend/zh/cmd/zhd` copied whole (~2.7k LOC, 14 files: `main.go`'s
  ordered recipe, `mount.go`, `intentwiring.go`, `session_eviction.go`,
  `evidence_review.go`, `researchpath.go`, `seed.go`, `setup.go`,
  `chatplane.go`, …). It is THE one place that names every shard and the
  daemon (go-rules 6). Rewritten imports; two things deliberately NOT
  wired: **wards** (the product's vault is not in the new tree — see
  below) and the donor's separate **MCP piece** (03's tools piece already
  mounts MCP; `mountMCP` becomes the tools piece).
- **`shards/engine/registrypiece`** — the registry's compose piece
  (`Provides "registry"`, Needs nothing — a root provider). Copied by
  reference from `backend/zh/registrypiece`; it lives in the engine shard
  because that is where the kernel's `registry` lives since 05.
- **`daemon/apiclient`** — the generated Go client (`gen.go`, 21k LOC)
  plus its hand-written `sse/` decoder. `task codegen` regenerates it
  there FROM the same contract (the donor's `backend/zh/apiclient` keeps
  regenerating too while the donor ships — the one generated write into
  the donor, recorded in 06).
- **`daemon/apiconformance`** — the client conformance suite (1.4k LOC):
  builds `./cmd/zbotd` FRESH in a temp dir, starts it in a throwaway
  home, drives one scenario per id through the generated client + SSE.
  Its binary target changes from the donor's `./zh/cmd/zhd` to the new
  `./cmd/zbotd`.

### Decision — a daemon WITHOUT wards is what 07 ships

The donor's root wires `agent-jk/wards` (the product's vault). That
package is not in the new tree and is not copied here: wards are a
product concern (03's record; 06's Decision 3), and `agent-jk` (08) is
where the vault lands. So the new `zbotd` binds **no `WardVault`** —
which is exactly the configuration 06's gate was built for: the ward
routes are absent (404), nothing else changes. This is the
any-combination guarantee proven at the binary level, and it is honest
about scope: a wards-less headless daemon is a complete, runnable
product for a user who has no wards. The ward-deletion coordinator stays
wired (dormant: its route is not mounted). *Amended 2026-12-05 (reviewer
P2):* the donor ran `warddelete.Coordinator.Recover` at startup to resume
a deletion staged before a crash; that needs the vault root, which this
daemon does not have — a staged deletion left by a vaulted daemon sharing
the home stays staged until 08 binds the vault and runs `Recover`.

### Decision — the allowlist promise is kept, measurably

05 recorded 10 engine names and 04 recorded 4 memory names as "harness
entry points the rebuilt root will call". This root calls them. AC3
requires the workspace-measured `deadcode` over the rebuilt tree to drop
to the **3 names deadcode cannot see through** (`NewWardGuard`, which only a product with a vault wires, and the two `.Def` dispatch names) (deadcode cannot see `domain.Tool`
interface dispatch), and the allowlist in `scripts/hygiene-gates.sh` to
shrink to exactly those. A promise the next change keeps — now kept.

### NOT in this change

`agent-jk` (the product: the vault + the embedded UI — 08). The CLI
(`cmd/zbot` — a client; the product's). Deleting the donor (its binary
still ships; the suite now measures the distance). The donor's
`backend/cmd/zbotd` (the OLD main — untouched, retired with the donor).

## Impact

- New: `daemon/cmd/zbotd`, `daemon/apiclient` (+`sse`),
  `daemon/apiconformance`; `shards/engine/registrypiece`.
- `task build:daemon` (the binary), `task test:conformance` re-pointed at
  the new binary; `task codegen` writes the client into `daemon/apiclient`
  AND the donor's copy (while it ships); the 5.3b drift gate hashes both.
- The deadcode allowlist shrinks from 17 names to 3.
- Docs: the goal doc's binaries row (`zbotd` = zh + shards + the daemon's
  main — now true), root `AGENTS.md` (how to run the new daemon), the
  sequencing README (07 done → 08 `agent-jk` is the last unit).
- Risk: high — the recipe has ~13 ordered engine setters and the memory
  distiller's lifecycle; the conformance suite is the oracle and it is
  strict (it is what "same behavior" means).
