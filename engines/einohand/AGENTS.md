# engine/einohand

Karta's second engine — a chess engine behind the one protocol
(`zh/domain.AgentEngine`), with different inner workings. It lives under
`engines/` (18), its own module `zbot/engine/einohand`; its closure is
`zbot/zh`, `zbot/shard/*` and itself (`boundary_test.go`, gates rule 6.6);
it never imports the first engine. Selected at build time since 23:
`daemon/boot/engine_einohand.go` (`//go:build einohand`) mounts it; the
product built with `task build:agent-jk-hand` carries it and no eino.

## What it is

- **One model-facing tool, `bash`** (`bash_schema.go`): FreeHand's schema
  exactly — `command`, optional `timeout_s`, required `description`. No
  builtins (`clock.now`, `echo` are never offered; the model runs `date`).
- **`karta` at the first token only** (`karta_command.go`): a command whose
  literal first word is `karta` is parsed once (POSIX-style quoting, `--json`
  captured verbatim, `--` for a literal task) and executed on this engine's
  own seam; a pipe, `sudo`, `$(…)`, `env`, `nohup`, `exec`, backticks or a
  quoted `karta` is a shell command and never reaches the verbs. Invalid
  after `karta` is a typed refusal, never a fall-through.
- **Inner names on the seam** (`capability_dispatch.go`): a verb resolves to
  an inner capability name (`memory recall` → `memory_recall`) and executes
  with THAT name — PreToolUse/PostToolUse hooks match it, the agent
  allowlist, the local-only rule (no shared-memory writes) and the builtins
  filter gate it, the durable tool row and the `tool_call` event carry it,
  while the assistant row's tool call keeps the wire name `bash`. Refusals
  are typed codes the model can read: `invalid_input`, `not_available`
  (the capability arrives in a later change), `not_offered`, `denied`,
  `ward_required`.
- **Discovery carries the arguments** (`help.go`): `karta help` lists every
  verb the run may use with a one-line summary; `karta help VERB` and
  `karta VERB --help` answer with the capability's description, its schema
  (`Def().ParamsJSON`, rendered) and an example derived from it — all from
  the live inventory, nothing executed and no hook run. `--help` alone is recognised before
  a verb's arguments are validated, so asking is never a parse error; a
  family (`karta help memory`) lists its verbs; a later, unoffered or
  unknown verb answers typed. Every parse-time refusal about arguments
  names `karta help VERB`. `karta --help` and `karta help --help` are
  `karta help`; a family alone names its list; a blank verb and a
  no-argument verb given words are `invalid_input`, never a panic. (26:
  the owner's session spent 9 of 12 requests discovering a schema the
  engine held.)
- **The lean driver** (`goal_driver.go`, `goal_engine.go`): over Eino's
  model and message types, not the first engine's ADK middleware stack —
  steering → request → model → rows → the tool's calls on the seam →
  repeat; bounded by steps, model calls, the deadline and cancellation.
  The run outlives the request that started it (the daemon's handler
  returns at once; `Cancel` is the seam). The exit sequence is fixed: the
  run becomes unreachable, undelivered steering is recorded, a lost
  durable write fails the run, the session-end hook's decisions precede
  the terminal frame, the execution row closes, the terminal frame is
  LAST, the channel closes once.
- **Hooks** (`capability_dispatch.go`): every decision is emitted (allow,
  warn, block); a runner error is a visible warn and refuses the call; the
  post-tool hook reads 4 KiB of the result, and its own words are
  sanitised in the frame — the first engine's shapes.
- **Steering** (`steering.go`): the first engine's shapes against the REAL
  store — the submission id is the queued event's id; the store writes the
  row and its receipt; then the queue; then the bus. Outcomes (dispatched /
  confirmed / undelivered) carry no payload text (the store refuses one)
  and go to the bus, not the run channel.
- **Durable-first** (`run_records.go`, constitution rule 4): every event
  is appended to the store, then published on the bus, then streamed; the
  rows are the store's own shapes so the Timeline Tree and the UI read
  einohand runs like any other's.

## Boundaries

- Imports: the kernel, the capability shards (store, providers, registry,
  hooks, compaction's request guard), Eino. Never `zbot/engine/eino`, never
  the daemon, never the product.
- The protocol is the obligation: `TestEinohandContractSuite` runs the
  engine-contract suite every engine must pass (`shards/engine/seams/
  contracttest`). Inner workings may differ from the first engine by
  design — what the first engine proves by machinery (exact-evidence
  replay, handoff admission, receipts) is not here; see `plan.md` §1.

## Entry points

- `New(Deps) *Engine` — `Deps`: the provider store, the store, the bus, the
  capability provider, the agent roster snapshot, the hook runner, the
  input budget, the default step bound and prompt, and the model builder
  (tests inject a fake).
- `RunGoal` / `Cancel` / `IsLive` / `Steer` / `Resume` (declared not yet).

## Tests (each named in the change's ACCEPTANCE)

`go test -race ./...` from this directory (GOWORK=off, CGO_ENABLED=1):
`TestEinohandEngineSeam`, `TestEinohandDurableEvents`,
`TestEinohandCommandRouting`, `TestEinohandInnerPolicy`,
`TestEinohandSteering`, `TestEinohandContractSuite`, `TestBoundary`. Every guard was
plant-falsified (tasks.md of change 19).
