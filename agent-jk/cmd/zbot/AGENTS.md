> 09: moved from the donor's cmd/zbot whole — the product's client, built as
> `agent-jk/bin/zbot` (`task build:cli`). Contract-only, enforced as gate
> row 5.5 on the PRODUCTION closure (the generated client and itself);
> its conformance-driven tests (`task test:cli`) run against the PRODUCT
> binary — they read wards, which zbotd does not serve.

# agent-jk/cmd/zbot — `zbot`, the terminal client

Karta's terminal client — a **contract-only view** of the `zbotd` daemon
(cli-foundation): it reaches the daemon through the generated client
(`daemon/apiclient`) and its SSE decoder (`daemon/apiclient/sse`)
only, and formats what the contract answers. No derivation, no file under
the daemon's home, no read of the contract or the daemon's config for the
address (the fallback is the daemon's documented default bind, a constant
here).

- **Boundaries** (rule 5.5b, gated): imports under `zbot/` are
  limited to `zbot/daemon/apiclient` (any file) and, in `_test.go`
  only, `daemon/apiconformance` (the suite its tests run). External:
  cobra. The Bubbletea TUI is a later slice.
- **Lifecycle** (`lifecycle.go`, `proc_unix.go` / `proc_windows.go`):
  `daemon start` executes the binary and reads none of its state; the one
  file it creates under the home is the detached mode's log (`<home>/
  zbotd.log`, one `*os.File` `O_APPEND` — never a pipe). `--home` is
  absolutized once and reaches every file as the flag AND `ZBOT_HOME`
  (the daemon honors the flag itself since daemon-parity-2; the env stays
  as belt-and-braces), plus `GO_TOKENIZER=<home>/data/cache/tokenizer` so
  the tokenizer library's init-time cache directory lands under the home;
  `daemon stop` is `POST /api/admin/shutdown` (a `RequestEditorFn` sets
  the guard's JSON content type and the optional bearer from
  `--token`/`ZBOT_TOKEN`) followed by a bounded wait for health to stop
  answering — "no longer answering", not "stopped": the listener closes
  before the process exits; `setNewSession` runs right after
  `exec.Command`, BEFORE anything is created under the home (Windows
  refuses detached mode there). `exec.Command`, never `CommandContext` (its
  cancel is SIGKILL); Ctrl-C in `--foreground` is `Process.Signal(SIGTERM)`
  through the child's handle — a foreground child shares OUR process
  group, so a group signal by pid would miss it. Readiness refuses a busy
  address (the probe bounded by `--timeout`; Ctrl-C during it never
  spawns), polls through the typed client, watches the child's exit, and
  never kills on a timeout — detached prints the pid and the log path,
  foreground stays attached and says so. `exitedMsg` / `timeoutMsg` are
  the two failure reports, unit-tested. The health probe is the `newHealthAPI` seam
  (the daemon it STARTS, not the root's provider).
- **The TUI** (`tui/`, its own package — `zbot tui [--session]`): the
  terminal view (sessions, the live thread, the composer) over the same
  seam; see `tui/AGENTS.md` (rule 5.5b: the subpackage imports apiclient +
  sse + the charmbracelet trio only; the CLI passes `*genAPI` through `tui.API`).
- **Entrypoints**: `NewRootCmd()` — `zbot [--address URL]` (flag →
  `ZBOT_ADDRESS` → `127.0.0.1:8787`) with `health`, `sessions list|show|
  watch`, `wards list`, `prefs get`. `root.go` resolves the address and
  builds the client once; `api.go` is the `API` seam over the generated
  client (typed calls; `Stream` over the RAW method with the status +
  content-type check — never the `…WithResponse` variant, which reads the
  whole body); `commands.go` formats. Output goes to the command's writers.
- **Exit codes**: 0 ok · 1 daemon (`code: message` from a contract
  `Error`), transport (`daemon unreachable at …`), or a failed start ·
  2 usage · 130 Ctrl-C during `watch` or `daemon start --foreground`.
- **Tests** (all run under `task test` — there is no TestMain early
  exit; each opt-in test skips itself): `root_test.go`,
  `commands_test.go`, `lifecycle_test.go` (the env/args matrix, the
  log-path rule, the busy refusal, usage errors), and — opt-in
  (`ZBOT_CONFORMANCE=1`, `task test:cli`) — `conformance_test.go`
  (the manifest through the suite's driver, the commands end to end) and
  `lifecycle_conformance_test.go` (the real daemon through the real
  command: foreground graceful stop with the reaped status, detached +
  status + the home reaching every file, the fresh home on the default
  bind, the refusal of a second daemon).
- An unknown id is the typed `404 not_found` BEFORE any stream
  (contract-parity closed `events.unknown-session`); `watch`'s 2 s hint is
  for a genuinely quiet session.
- **`zbot daemon setup`** spawns `zbotd --setup` as an attached child
  with `daemon start`'s spec (`--home`, `ZBOT_HOME`, `GO_TOKENIZER`),
  streams its output and returns its exit status — the CLI stays
  contract-only (rule 5.5b: no alaya/config import). `daemon status`
  appends the memory-embeddings line from health's closed reason codes.
