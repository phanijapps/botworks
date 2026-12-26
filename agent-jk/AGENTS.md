# agent-jk

THE PRODUCT — module `zbot/agent-jk`, rule 6.3: it composes zh + the
shards + the daemon; **nothing below it imports it** (enforced both ways
in `scripts/gates.sh`, plant-falsified). Karta.

## What it is

The composition recipe is `daemon/boot` (07 wrote it, 08 made it a
library). This module adds the one thing no shard may own — **the ward
vault** — and binds it:

- `wards/` — the vault (bootstrap, conf + the four-rule lint,
  `TouchLastUsed`, the v2 migration, roster/detail). It IS the seam's
  `domain.WardVault` (+ the policy reads the seam added). Its ward types
  are aliases of `zh/domain`'s — one definition.
- `wardtools/` — the per-session host and the file/shell tools. The host
  IS the seam's `domain.WardHost`: `Active()` is the engine's view
  (`WardView{Name, Dir}` — 34, `Dir` for reading); the rich read is
  its own. The source guards here are the security
  boundary the engine's re-authorization depends on.
- `ui/` — the web UI (Svelte 5; moved in 09 from the repo's old top-level
  UI dir). The product binary
  embeds its build (`ui_embed.go`, `-tags embedui`) and serves it from `/`
  AFTER every contract route — an unknown `/api/*` stays the API's 404,
  never the app shell (`daemon/server.MountUI`). `task check:frontend`,
  `task build:ui`; `task build:agent-jk` does both then embeds.
- `cmd/zbot/` — the terminal client (moved from the donor in 09), built as
  `agent-jk/bin/zbot` (`task build:cli`). Contract-only: the generated
  client and itself — gate row 5.5. `task test:cli` runs its tests against
  the PRODUCT binary (they read wards).
- `main.go` — `boot.Main(Config{Name: "agent-jk", Wards: openWards, UI:
  embeddedUI()})`.
  `openWards` (`wards_provider.go`) is the factory the recipe calls once
  the config is loaded: resolve the vault root (rule 1 — OUTSIDE ~/.zbot,
  `~/Documents/wards` by default, a root inside the home is rejected),
  seed templates write-once, migrate additively, open, and wrap as the
  `domain.WardProvider` (`Vault()` + `NewHost()`).

Since 09 the product has both faces: the UI embedded (with the tag) and
the CLI beside it. Without the tag the binary is the daemon with wards and
no face — still a complete product.

## The product's extras (20)

- `cmd/karta`: the run bridge's `karta-bridge` client binary, built beside the product
  (built by `task build:agent-jk`); a script's `karta` call runs it — nothing
  of the daemon's or an engine's.
- `wardtools`: each session gets a run directory under the home
  (`wardtools.Host.SetRunDir`), the shell's working directory when no ward is
  entered; with a run bridge on the context the shell writes a `karta` shim
  and a `BASH_ENV` function under `<rundir>/.karta/` — never in a ward.

## Run it

`task build:agent-jk` → `agent-jk/bin/agent-jk` (UI embedded);
`task build:cli` → `agent-jk/bin/zbot`. Both take `-home <dir>`.
The ward vault root: `wards.vault_root` in config.yaml (absolute), else
`~/Documents/wards`. `GET /api/wards` lists it.

## Verification

`task test:agent-jk` (vet + `-race` over the vault, the host/tools — the
source guards, containment, the tool plane against a REAL vault: the test
that caught a nil-vault panic on `ward_use` no HTTP scenario could see)
and `task lint:agent-jk`; both in `verify`, with `build:agent-jk`.
`task check:frontend` (svelte-check 0 errors + build), `task build:ui`,
`task test:cli` (against the product). `task test:conformance:product` —
the suite builds this binary FRESH (untagged: no UI) and
drives every scenario: the vault scenarios run and pass here and skip on
zbotd; `wards.unwired` is the inverse. `task hygiene` measures this
module in every row. The deadcode row allowlists no name (30).

- `wardProvider.Capabilities()` (15): the product publishes the ward tools'
  capability — its provider and planes are the product's account (38d took
  the text fields); the
  root relays it into the registry. The chat plane binds those tools to
  its sticky host; a research run uses its own host's.
