---
id: docs.architecture.technical
title: Technical architecture
type: narrative
area: architecture
status: active
summary: The runtime and repository map: clients, the daemon, the engine, storage — and the dependency direction between the units.
tags: [architecture]
updated: 2026-12-23
---
# Architecture

This is the map of Karta’s current runtime and repository boundaries.

```text
Browser SPA · zbot CLI · Wails window
           │ local HTTP / SSE (generated bindings)
           ▼
daemon/boot → daemon/server → daemon services + domain.AgentEngine
           │                       │                   │
           │                       │                   └─ engines/einohand
           │                       │                       (run loop, bash, karta verbs)
           │                       └─ runtime store → SQLite (conversations + Timeline)
           └─ mounts domain capabilities ┬─ tools / MCP
                                         └─ Alaya → LadybugDB
```

The product binary in [`agent-jk/`](../../agent-jk) binds the ward vault and embeds
its SPA; the headless [`zbotd`](../../daemon/cmd/zbotd) invokes the shared
[`boot.Run`](../../daemon/boot/boot.go) recipe without those product bindings. Wails
launches the product as a sidecar and opens the UI it serves; it does not host
another agent runtime. [`contracts/openapi.yaml`](../../contracts/openapi.yaml) is the
HTTP/SSE contract.

## Dependency boundaries

These are allowances for **project imports**; see the full rules and enforcement
in [Engineering Rules](../rules-index.md). The first five rows are the
server/product layers; the desktop is a separate client-only module.

| Unit | Responsibility and allowed dependency direction |
| --- | --- |
| [`zh/`](../../zh) | Stdlib-only harness: `compose`, `domain`, `eventbus`, `progress`. No other project module. |
| [`shards/`](../../shards) | Tools/MCP and memory/Alaya, separate modules. A shard can use `zh` and itself, never another shard or the engine. |
| [`engines/einohand/`](../../engines/einohand) | Sole agent engine; may use `zh` and shards, never daemon or product. Only the engine imports Eino directly; `lib/` does not. |
| [`daemon/`](../../daemon) | Composition, transport and services. May use `zh`, shards and engine, never product or desktop. |
| [`agent-jk/`](../../agent-jk) | Product, wards, ward tools, embedded UI, `cmd/zbot` client and `cmd/karta` run-bridge client. May depend down the stack, never on desktop. |
| [`desktop/`](../../desktop) | Desktop process manager and Wails window. The only other project package in its closure is `daemon/apiclient`. |

The engine root prepares and drives runs, budgets model work, handles steering,
and dispatches model-visible `bash` calls. [`bashtool`](../../engines/einohand/bashtool)
defines that schema; [`agents`](../../engines/einohand/agents),
[`delegation`](../../engines/einohand/delegation), [`skills`](../../engines/einohand/skills) and
[`mcp`](../../engines/einohand/mcp) organize run commands. The
[`compaction` bridge](../../engines/einohand/compaction) connects Eino to the policy in
[`lib/compaction`](../../engines/einohand/lib/compaction).
[`lib/`](../../engines/einohand/lib) contains framework-free runtime packages for
storage, configuration, registry, provider/model routing, prompts, hooks,
resource indexing and shared seams. There is no `shards/engine` module.

The store reads each execution's recent window and marker in one snapshot.
A root marker needs a source boundary and a summary in the same execution.
A child uses its own marker. The agent reads strictly before its goal.
On overflow, the earlier projection is limited to 10,000 rows and 16 MiB of
message payload, in addition to the recent window and its lookback row.
An incomplete exchange stays in the transcript. Only complete call/result
groups enter provider history.

The daemon's exact-evidence policy rejects semantic replacement of older
messages. The request planner can fold matching previews under working
budget pressure. It compares the full retained body and capability within
the current request, excludes truncated results and location claims, and
keeps the latest matching evidence. The model's hard guard checks the final
request. No summary model is invoked.

Quick Chat sorts its effective tool definitions by name on the wire. Each
exchange or agent run measures the definitions it actually binds once.
Tool-free requests count zero definition bytes. Subsequent turns resolve
their own configuration, permissions and provider bindings. Cache usage
comes from provider reports. An absent counter stays unknown.

Quick Chat usage is stored in one aggregate snapshot per chat session.
The completion transaction records the last successful response alongside
the answer and increments both totals. A failed attempt records known
usage without replacing the last answer. Clearing resets the current
scope and last response in the transcript deletion transaction. Root
execution counters can include agent work, so legacy sessions retain
those counters separately. Direct chat coverage is unknown before the
first tracked exchange. The session state endpoint publishes the snapshot
independently of transcript pagination.

Automatic recall uses the same realm checks across keyword, graph and
vector hits. Quick Chat requests up to six hits from the user and shared
realms. A root agent can also read its own ward, subject to its recall
settings and configured record limit. Both callers pass their authorized
scope to `sysprompt.PrepareRecall`, which checks it again and excludes
resource indexes and superseded or ended records. Each caller budgets
6,000 bytes for escaped evidence bullets and the omission notice, plus
fixed framing. Exact duplicates share one statement with their distinct
source dates. Agent recall counts graph evidence separately. A short matching recall
question can use a soft cumulative allowance alongside the per-request
hard guard. The ledger counts provider reports independently and uses
estimates for missing data only in its planning decisions. A reserve
covers one tool-free synthesis. The final prepared request must fit.

Quick Chat reads suggestion settings before scanning skills. A disabled
offer skips discovery. Explicit selection and search keep their own
authorization checks. The clearing planner reuses the measured request
size when it leaves the request intact. Replacements trigger a fresh size
check. The service keeps the exchange lock across a turn because the
active ward and conversation root are shared. Named research sessions
use their own leases.

The direct stream delivers content before completion. A broken stream
leaves acceptance uncertain. The client reads the transcript with bounded
retries, merges pages against the latest delivered sequence and respects
clear and deletion epochs. A reconnect cannot issue a second send.
Attachment recovery still uses the submission ID.

Both execution paths observe completed batches with a five-round tracker in
`zh/progress`. It compares operation, arguments, failure and evidence without
retaining the raw fields. The first repeat prompts a correction. A fourth
identical or alternating failure prompts an alternative. Five failure-only
rounds confirm a stall. A read may be polling, so successful reads receive
advice only. Partial results and successful stateful work break the cycle.
Steering and grants reset the agent tracker. Child runs use their own state.
Guidance is request-only. The timeline records each decision, and the
existing execution record carries the incomplete outcome and token usage.

The first literal word `karta` selects the direct command parser. It
recognizes quoted text and JSON as data and rejects unquoted shell operators
before dispatch. Result cards use strict decoding and only stage after hook
approval. Ordinary scripts retain their interpreter's native grammar.

Shell observation separates argument parsing, routing, hooks, setup,
process start, waiting, output handling and publication. A long wait can
emit one elapsed-time notice. Cancellation releases pending delivery before
the command returns. The login shell retains its working directory, profile
and environment policy.

Managed jobs wrap the same shell path with a durable receipt. The engine
binds the session, execution, run attempt, tool call and ward before the
product starts the process. Jobs use the shell's hook and deadline policies.
The session owner can read or cancel a job only under current authority.
The store records the lifecycle and timeline event together. The calling
model receives the bounded output. Job telemetry and the saved tool result
exclude private output. A restart marks unresolved jobs interrupted without
signalling a process or repeating the command.

A model round can overlap up to four adjacent host-approved reads. Agent
discovery uses immutable roster snapshots and attachment listing is bound
to the authorized session. Active tool hooks and mutable work serialize
dispatch. The caller joins workers and publishes decisions and results in
request order. Each execution owns its admission, headroom and progress.

## Sessions and local state

A session is a conversation (`chat` or `research`, with an optional ward).
Its executions can have parent/child relationships; messages have a
per-session sequence, and Timeline events carry execution and parent IDs where
applicable. The [session event endpoint](../../daemon/server/events_handlers.go)
subscribes to live events before replaying durable ones, sends a `replay_done`
boundary, then streams the live tail. The [schema inventory](../reference/db-schema.md)
is generated from a fresh SQLite store.

| Path under `~/.zbot/` | Contents |
| --- | --- |
| `data/zbot.db` | Sessions, executions, messages, compactions, durable Timeline and supporting records |
| `data/alaya/` | One LadybugDB containing memory records and the knowledge graph |
| `agents/`, `skills/`, `hooks/` | User-owned control-plane files |
| `config/` | Prompt kinds, providers, MCPs, schedules, daemon-owned UI preferences |
| `runs/<session>/` | Disposable run workspace and bridge state |

The ward vault is user data outside the Karta home; provider credential values
live in the OS keyring. See [Security](security.md) for the trust boundary.
