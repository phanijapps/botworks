# Tasks

## 0. Decisions (operator) — D-N1–D-N5 in design.md

- [x] 0.1 Decided (operator, 2026-11-29: "go finish the queues"): D-N1–D-N5
  AS RECOMMENDED; the shutdown posture is the conservative default
  (mutation guard + the bearer when a token is set) — the veto point is
  recorded in D-N3.

## 1. The home reaches every file

- [x] 1.1 `server.SetHome(home)`; `uiPrefsHome()`/`distillationPath()`
  use it with the env chain as the fallback; `main.go` sets it. Verify:
  handler tests with `ZBOT_HOME` unset and a server home → the prefs +
  distillation files land under it; the lifecycle test (d) passes with the
  child's env NOT carrying `ZBOT_HOME` (a new variant).

## 2. `chitta.extension_dir`

- [x] 2.1 `config.ChittaConfig.ExtensionDir` + validation (absolute);
  `main.go` wires `ladybug.ExtensionDir` before `chitta.Open`. Verify:
  config tests (the key parses; relative fails naming the key); the
  lifecycle harness starts a daemon whose binary has NO `third_party/`
  beside it, from an unrelated cwd, with the key naming a copy — healthy.

## 3. Caches under the home

- [x] 3.1 `chitta.EmbedModelDir(home)`; the tokenizer dir pinned by the
  LAUNCHER (`GO_TOKENIZER` in `childSpecFor` and the fixture; the daemon
  cannot move the library's init-time dir — G1 F1); `tools/embed-setup
  --home` via `config.ResolveHome`. Verify: the fixture's `TestFixture`
  asserts `<home>/data/cache/tokenizer` exists and the fake HOME's
  `~/.cache` does not; lifecycle test (b) asserts the same for a
  CLI-launched daemon.

## 4. The shutdown endpoint (contract-first)

- [x] 4.1 `contracts/openapi.yaml`: `POST /api/admin/shutdown` (202
  `ShutdownAccepted`, 401, the guard's 403/415); `task codegen` (zero
  drift). Verify: the generated `ShutdownDaemon` in all three bindings.
- [x] 4.2 The handler: behind the guard; the bearer when `apiToken` is
  set; 202 then `s.shutdown()` after the response flushes;
  `SetShutdown(func())`; `main.go` wires the root context's cancel.
  Verify: handler tests — 202 + the callback fires; 401 with a token set
  and none/wrong sent; a non-JSON content type → 415 before the handler.
- [x] 4.3 `zbot daemon stop` (`--token`/`ZBOT_TOKEN`; 202 → poll → exit 0;
  still answering → exit 1; 401 → the hint). Verify: unit tests of the
  shape; the lifecycle test (b) ends with `daemon stop` and asserts
  health stops answering.

## 5. Docs and the manifest

- [x] 5.1 `docs/development/cli.md` (`daemon stop`; the token;
  `--home` suffices; `extension_dir`; the cache move + "run `task
  setup:chitta` once more"; the tokenizer caveat); `backend/AGENTS.md`
  (the closed/partial gaps); `cmd/zbot/AGENTS.md`. The manifest: three
  gaps removed, `tokenizer.cache-location` narrowed to "PARTIALLY
  closed"; the `cli` spec's lifecycle gains `stop` (archived with this
  change). Verify: no stale "gap" claim.

## 6. Final gate (integration only)

- [x] 6.1 `task lint:backend`, `task gates:backend`, zbot-reviewer (terra);
  every P0/P1 fixed, P2s dispositioned in findings.md.
- [x] 6.2 `CONTRACT_CHANGE=1 task verify` with the dev stack stopped
  (restart after). Verify: green, or the exception in signoff.md.

## Workflow follow-up

- `openspec archive daemon-parity-2 -y`; audit the three synced specs;
  `openspec validate --specs`. Then `web-replay-parity`, then the TUI
  (Bubbletea + Lipgloss). Update `docs/SESSION-HANDOFF.md`. Stage
  explicitly; push only when the operator says.
