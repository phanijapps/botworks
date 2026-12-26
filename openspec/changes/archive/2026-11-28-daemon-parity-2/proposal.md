# Proposal

## Why

`contract-parity` closed the four gaps that were the contract's to fix.
Four of the nine that remain are the daemon's: the home a client names
does not reach two of the daemon's files; the vendored LadybugDB
extensions are found only by a working-directory walk (plus, since
`cli-lifecycle`, next to the binary); there is no way to stop the daemon
through the contract; and two derived caches land in the operator's
`~/.cache` regardless of the home.

1. **`--home` is ignored by `uiPrefsHome()` and `distillationPath()`**
   (`internal/server/ui_preferences_handlers.go:32–41`,
   `distillation_handlers.go:17–24`: `ZBOT_HOME` → `~/.zbot`), while
   `ResolveHome` honors the flag (`config/resolve.go:23–33`). The CLI
   passes both as a workaround; the daemon should honor its own flag.
2. **Extension discovery** (`chitta/internal/ladybug/db.go`): `ExtensionDir`
   is declared and set by nothing; a binary installed away from the
   checkout (`~/go/bin/zbotd`) cannot start from an arbitrary cwd.
3. **No shutdown endpoint**: neither the UI nor the CLI can stop the
   daemon through the contract; the CLI prints a pid for `kill`.
4. **Caches outside the home**: the fastembed model at
   `~/.cache/fastembed` (`chitta/embed.go:179–184`, `cmd/zbotd/main.go:158`)
   and the tokenizer at `~/.cache/tokenizer` (`sugarme/tokenizer`'s
   `CachedDir`, `XDG_CACHE_HOME` ignored) — against constitution rule 1's
   letter, and the suite's fixture needs a fake `HOME` only because of them.

## What Changes

- **The home reaches every file**: `server.New` takes the resolved home;
  the two resolvers use it (the env stays as the fallback for tests and
  older wiring). `zbot daemon start` keeps passing `ZBOT_HOME` as
  belt-and-braces; the lifecycle test proves `--home` alone now suffices.
- **`chitta.extension_dir`**: a config key (absolute; relative is a load
  error) wired to `ladybug.ExtensionDir` before `chitta.Open`; the exe-dir
  and cwd walks stay as fallbacks. `task setup:chitta` is unchanged for
  the checkout; an installed daemon names its directory.
- **`POST /api/admin/shutdown`** (CONTRACT_CHANGE=1): 202 `stopping`, then
  the SIGTERM path. Guarded by the existing mutation guard (loopback Host,
  JSON content type, same-origin Origin) — a cross-site page cannot forge
  it — and by `server.api_token` as a bearer when set. `zbot daemon stop`:
  the endpoint, then a bounded wait for health to stop answering.
- **Caches under the home**: `chitta.EmbedModelDir(home)` →
  `<home>/data/cache/fastembed`; the tokenizer library's dir is pinned
  under the home by the LAUNCHER (`GO_TOKENIZER` — the library creates it
  at its own init; a directly launched `zbotd` leaves an empty
  `~/.cache/tokenizer`, the partially-closed residual);
  `tools/embed-setup` takes `--home` and warms the same place. The
  conformance fixture's fake `HOME` seeding shrinks to `~/.lbdb`.
- **Out of scope**: the five web replay gaps (`web-replay-parity`); a UI
  stop button (the web client has no bearer plumbing); draining open
  event streams on shutdown so the process exits 0 without the grace
  (deferred since cli-lifecycle); vendoring the tokenizer library so its
  init-time directory follows the home (the launcher's variable is the
  partial fix; a follow-up).

## Capabilities

### New Capabilities

_None._

### Modified Capabilities

- `api-contract`: the shutdown endpoint.
- `cli`: "Daemon lifecycle" gains `stop`.
- `config-plane`: `chitta.extension_dir`; derived caches under the home.

## Impact

`contracts/openapi.yaml` + codegen; `cmd/zbotd/main.go` (home → server,
`ExtensionDir`, the caches, the shutdown cancel); `internal/server`
(`SetHome`, the two resolvers, the handler + its bearer), `chitta/embed.go`
+ `tools/embed-setup`, `internal/config` (the key + validation);
`cmd/zbot` (`daemon stop`); the conformance fixture (no fake HOME beyond
`~/.lbdb`); docs. Final gate: `CONTRACT_CHANGE=1 task verify` (stack
stopped); zbot-reviewer.
