---
id: docs.development.cli
title: The CLI (`zbot`)
type: narrative
area: development
status: active
summary: Karta's terminal client: a contract-only view of the zbotd daemon.
tags: [cli, go]
updated: 2026-12-19
---
# The CLI (`zbot`)

Karta's terminal client: a **contract-only view** of the `zbotd` daemon.
It reaches the daemon through the generated client
(`daemon/apiclient`) and its SSE decoder only, and prints what
the contract answers — nothing is derived, nothing under `~/.zbot/` is
opened, and the daemon's address never comes from its configuration.

```
cd backend && go build -o /tmp/zbot ./cmd/zbot    # `task build` is `go build ./...` and discards binaries — use -o
/tmp/zbot --help
```

## Where it talks

`--address URL`, else `ZBOT_ADDRESS`, else the daemon's documented default
bind (`http://127.0.0.1:8787`, a constant in the CLI). A bare `host:port`
gets `http://`.

## Access through SSH

Set the listener in the daemon's active `config.yaml` and restart that instance.

```yaml
server:
  address: 127.0.0.1:8787
```

From the client machine, use the host's existing OpenSSH service.

```sh
ssh -N -o ExitOnForwardFailure=yes \
  -L 127.0.0.1:18787:127.0.0.1:8787 operator@karta-host
```

Open `http://127.0.0.1:18787/` in the browser. From a second terminal, check health and observe a session from `zbot sessions list`. Then check that the direct request fails from the client machine.

```sh
zbot --address 127.0.0.1:18787 health
zbot --address 127.0.0.1:18787 sessions watch SESSION_ID
curl --connect-timeout 3 http://karta-host:8787/healthz
```

OpenSSH authenticates the operator. A key that can forward to the daemon grants access to the full local API. Keep the client side of the tunnel on loopback as shown.

## Programmatic stdio

Run `zbot stdio` locally or `ssh -T operator@karta-host zbot stdio` on a trusted host. It reads one UTF-8 JSON-RPC 2.0 request per line on stdin, writes responses and notifications on stdout, and sends diagnostics to stderr. Read stdout while writing requests so progress can flow concurrently. This command uses Karta JSON-RPC version 1.

| Request | Parameters and behavior |
|---|---|
| `initialize` | Send `protocol_version: 1` first. The response echoes the version. |
| `session.create` | Creates a research session and returns its `id`. |
| `session.attach` | `session_id` reads the existing session state. |
| `session.subscribe` | `session_id` replaces the current stream. `session.event` notifications include the session, the original request ID as `subscription_id`, and the original `event` and `data`. Deduplicate persisted Timeline events by `data.id`. `session.events_closed` reports the stream's end or error. |
| `session.unsubscribe` | Ends observation on this connection. |
| `goal.submit` | `session_id`, client-generated `submission_id`, and `input` with `goal`, optional `model` as `provider/model`, and optional `budget`. Returns the stored receipt. |
| `goal.read` | `session_id` and `submission_id` read the receipt including saved output. |
| `goal.cancel` | `session_id` and `submission_id` request cancellation of that attempt. Read the receipt for its settled outcome. |

After initialization and session creation, submit a goal with the returned session ID and a model configured on the daemon.

```jsonl
{"jsonrpc":"2.0","id":3,"method":"goal.submit","params":{"session_id":"research-123","submission_id":"client-001","input":{"goal":"Summarize open items","model":"local/m"}}}
{"jsonrpc":"2.0","id":4,"method":"goal.read","params":{"session_id":"research-123","submission_id":"client-001"}}
```

Keep the `submission_id` and input before sending. After a disconnect, initialize again and repeat the same submission or read its receipt. The JSON-RPC request ID can change. Changing the goal, model, or budget under the same submission ID returns `submission_conflict`. Closing stdin detaches from accepted work. A daemon restart can interrupt the run, and the receipt then reports `interrupted` with any saved output.

## Commands (the foundation slice)

| Command | What it prints | Exit |
|---|---|---|
| `zbot health` | `service zbotd · status ok · version …` | 0 |
| `zbot sessions list` | one line per session: id · type · ward · status · title · updated; `… truncated (next cursor …)` when the list is | 0 |
| `zbot sessions show <id>` | the session's state (type, status, ward, intent analysis, executions) and the LAST 100 transcript rows (one request, `before_seq=0`); when more exist: `… earlier messages (truncated; page back with before_seq=N)` on stderr | 0 / 1 (typed 404 → `not_found: no such session`) |
| `zbot sessions watch <id>` | one line per streamed event — the replay first, then the live frames — until the stream ends or Ctrl-C | 0 / 1 (typed 404 for an unknown id) / 130 (Ctrl-C) |
| `zbot wards list` | one line per ward: name · title · lint · findings · archetype | 0 |
| `zbot prefs get` | the stored layout, appearance and reserved epoch as the daemon returns them (saves nothing) | 0 |
| `zbot stdio` | versioned JSON-RPC messages on stdout | 0 on EOF, 1 on a local stream error |
| `zbot daemon start` | detached: `zbotd <pid> at <address>` once health answers; `--foreground`: attached until Ctrl-C | 0 / 1 (busy address, early exit, timeout) / 2 / 130 (Ctrl-C) |
| `zbot daemon status` | `zbotd ok · zbotd · version … at <address>` + `memory embeddings <on (model) · N pending | off — <reason>; run zbot daemon setup>` | 0 / 1 |
| `zbot daemon setup` | runs `zbotd --setup` attached: fetches the ONNX runtime and the embedding model ONCE under the home (digest-pinned), smoke-tests, prints paths and sizes | 0 / 1 |
| `zbot tui` | the terminal view (sessions · thread · composer) until `q` or Ctrl-C; `--session <id>` opens a thread | 0 |
| `zbot daemon stop` | `zbotd stopping (no longer answering) at <address>` — through `POST /api/admin/shutdown`, then a bounded wait | 0 / 1 (401/403 typed, or still answering) |

Exit codes: **0** ok · **1** daemon (`code: message` from a contract
`Error`), transport (`daemon unreachable at <address>: …`) or a failed
start · **2** usage (unknown command, bad flag, bad address, `~` in
`--home`, detached without `--home`) · **130** Ctrl-C during `watch` or
`daemon start --foreground`.

`watch` prints `-- replay done (N events) --` to stderr once: the daemon's
replay boundary is on the wire (the `replay_done` control frame). A frame
that arrives twice around that boundary (the live subscription precedes
the replay) is printed once. On an unknown id `watch` fails fast with the
typed 404 (`not_found: no such session`) — the daemon answers it before
opening any stream. A quiet
session (nothing to replay, no live run) is reported after 2 s as
`stream open, no events yet`; Ctrl-C stops it. The quick-chat `default`
row is created by the first message, so before that `watch default` —
like `show default` — is a 404.

## Lifecycle

```
cd backend && go build -o zbotd ./cmd/zbotd      # `task build` is `go build ./...` — it discards the binary
zbot daemon start --home ~/.zbot --daemon agent-jk/bin/agent-jk
zbotd 12345 at http://127.0.0.1:8787
zbot daemon status
zbotd ok · zbotd · version dev at http://127.0.0.1:8787
```

`daemon start` runs `zbotd` as a separate process — **detached by
default** (a new session; stdin on `/dev/null`; stdout and stderr appended
to `<home>/zbotd.log`, the one file the CLI itself creates under the home,
read only to report a failed start) or **attached with `--foreground`**
(Ctrl-C is the daemon's graceful stop; exit 130). `--home` reaches every
file the daemon writes: it is passed as the daemon's flag AND set as
`ZBOT_HOME` (two of the daemon's files honor only the latter); without
`--home` nothing is set and the daemon resolves its own home (flag →
`ZBOT_HOME` → `~/.zbot`) — which is why **detached mode requires
`--home`** (the log needs a home). `--address` is the address the CLI
EXPECTS the daemon on (the daemon's own `config.yaml` decides where it
listens — the CLI never reads it); `--daemon` names the binary (default
`zbotd` on `PATH`); `--timeout` (15 s) bounds the wait for health.

What `start` does, in order: refuses if something already answers at the
expected address (no second daemon on a busy bind); spawns; polls health
while watching the child — if it exits first, `zbotd exited with status
N` plus what it appended to the log (exit 1); on success prints the pid
and the address; on a timeout — detached or foreground — it says the
daemon is STILL RUNNING with its pid, shows only this run's appended lines
(the foreground has no log and says so, and stays attached), and never
kills it (a slow start may still succeed — you decide). Ctrl-C during the
pre-spawn probe spawns nothing.

Stopping: `zbot daemon stop` posts `POST /api/admin/shutdown` (the
daemon's SIGTERM path: the listener closes at once, in-flight requests
drain within a 5 s grace, an open event stream is cut at that grace and
the process then exits 1 — pre-existing). When the daemon sets
`server.api_token`, pass it with `--token` (or `ZBOT_TOKEN`); a daemon on
an EXPOSED bind refuses the stop until a token is set (403
`token_required`) — never an unauthenticated remote stop. `kill -TERM
<pid>` still works. The log is not rotated; point logrotate at it if it
grows.

`--home` now reaches every file the daemon writes (the daemon honors its
own flag); `zbot daemon start` still sets `ZBOT_HOME` in the child's
environment as belt-and-braces. A daemon installed away from the
checkout needs `alaya.extension_dir` in its `config.yaml` — the absolute
path of the directory holding `libfts.lbug_extension` and
`libvector.lbug_extension` (relative is a load error). The embedding model
cache lives at `<home>/data/cache/fastembed` and the ONNX runtime at
`<home>/data/cache/onnxruntime` (never `~/.cache`): run `zbot daemon
setup` once per home (`--home <dir>` for another home). The tokenizer library creates its cache directory at
its own init; `daemon start` pins it under the home through
`GO_TOKENIZER` — a directly launched `zbotd` still creates an empty
`~/.cache/tokenizer` (a third-party side effect; nothing is written
there).

On Windows only `--foreground` is available.

## Semantic recall — `zbot daemon setup`

The memory's vector lane needs two artifacts the daemon never fetches
itself: the **ONNX Runtime** library (Microsoft's official NuGet package,
digest-pinned) and the **embedding model** (`BAAI/bge-small-en-v1.5` from
Hugging Face, each file digest-pinned). `zbot daemon setup` runs
`zbotd --setup`, which fetches both once under the home
(`<home>/data/cache/onnxruntime/…`, `<home>/data/cache/fastembed/…`),
verifies every digest, smoke-embeds through the staged copy, prints the
paths and sizes, and exits; restart the daemon afterwards. `zbot daemon
status` then reads `memory embeddings on (<model>) · <N> pending` from
health; when it is off, the line names the reason and this command. The
first start after setup embeds the existing records in a draining
backfill (the pending count falls to 0 within seconds). Settings →
Advanced shows the same state.

## The knowledge ontology — `knowledge_schema`, `/api/knowledge/types`

The memory's types are DATA, not code (knowledge-ontology): an
`OntologyType` registry in the alaya database (schema v5) — the seven
entity roots and ten relation roots seeded with a definition each, every
type name already stored registered verbatim as a retired legacy entry for
review — and a `TypeProposal` per session as the evidence. The distiller's
prompt carries the registry; the model reuses an accepted type or proposes
at most 3 per session (a snake_case name, a one-sentence definition, an
accepted parent); a pending proposal's entities carry the parent until
three MATCHING sessions (name + parent + definition) accept it; the
operator accepts earlier, and a retired/legacy name after review. The
caps are visible everywhere (128 accepted, 64 pending): at the accepted
cap a candidate is BLOCKED — recorded as a `accepted_limit` row that a
later vote does not override; the operator retires one and decides. An
entity keeps its coarse root (`type`) and
gains its precise type (`ontology_type`, searched by the type or any of its
descendants). Surfaces: the eighth agent tool `knowledge_schema`;
`GET /api/knowledge/types[?kind&status]`, `GET /api/knowledge/types/{id}`,
`PATCH /api/knowledge/types/{id}` (`expected_revision` + `accept|retire`;
the `api_token` bearer when one is set; typed 409s: `stale_revision`,
`protected_root`, `live_children`, `accepted_limit`); Settings → Advanced →
Knowledge types (the quota usage and each type's evidence — proposing
sessions, conflicts, refusals). One session's distillation is ONE
transaction (votes, entities, observations, relationships, the success
marker) — a failure anywhere leaves nothing. A relationship whose name is
not a declared entity of the extraction (or is malformed) is skipped and
reported, never silently dropped; the daemon log carries every batch's
account (`distiller: session …: <refusals, skips, votes>`). A failed
attempt (malformed output) counts toward the dead-letter limit but stays
retryable — the next pass's success commits. Governance check: `go test
./distiller/ -run TestOntologyGovernance` (frozen extractions, no LLM).

## Browsing memory — `GET /api/memory/records`, `GET /api/knowledge/entities`

Contract 0.5.1 (memory-browse, memory-browse-exposed): four read-only endpoints over Alaya —
`GET /api/memory/records` (the agent's hybrid recall with its filters:
`q`, `kinds`, `tags`, `subject`, `entity_id`, `since`, `until`, `limit`
1–100; top-N, no cursor), `GET /api/memory/records/{id}/history` (the
revision chain both ways, bounded at 20 with `truncated`),
`GET /api/knowledge/entities` (`q` prefix, `type` coarse root,`
`ontology_type` precise with descendants, `limit`), `GET
/api/knowledge/entities/{id}?depth=1&limit=24` (the dossier; a nil or
non-matching anchor is 404). The daemon's resource-index kinds never
surface; every generated binding failure is a typed 400 (`invalid_input`,
naming the parameter) on every route. They follow the GET policy of every
other read — the Host guard on a loopback bind, served on an exposed bind
(the loopback-only refusal was withdrawn by the operator's decision: the
daemon and the frontend run on `0.0.0.0`). Responses are `Cache-Control:
no-store`; the query is never logged. The web client's
**Memory** workspace is in the main navigation beside Wards. Its Records
and Connections modes page through loaded results without additional
requests. The browser does not HTTP-cache these responses; the workspace
reuses a bounded set in memory until refresh or exit, and only fetches
relationship evidence or revision history when opened. Conformance
scenarios `memory.search` and `knowledge.entities` run
against a seeded fixture (`zbotd --seed-memory <file>`: the real
distillation path into a fresh fixture home). A `zbot memory` command is a
follow-up; today the CLI verifies the surface through the conformance
suite only.

## Relationship evidence — `GET /api/knowledge/relationships/{id}`

Contract 0.6.0 (distill-relations): one edge with its derived summary —
`support` (distinct sessions), the `basis` mix (`unrecorded` for a legacy
edge), first/last support and `type_status` (`accepted`, `proposed`,
`retired`, `unregistered` for a label the registry never took) — its
type's definition, and its contributions (bounded by `limit`, newest
first, `truncated`): each with its provenance, basis, the requested type
when the edge was written under a pending type's parent, the asserted
endpoints, the record ids and the records themselves (superseded ones are
historical). Schema v6 adds the `RelationshipContribution` ledger (no
backfill: legacy edges keep their fields and gain no fabricated evidence).
On the daemon side: relation types go through the registry's proposal
loop (`kind: relation`, the parent an accepted relation type); the
distiller's relationship cites `evidence_observations` (original slots)
and a `basis`; an `inferred` edge is a candidate, never written; a
`stated`/`implied` edge without usable evidence is skipped and reported;
`knowledge_connect` accepts only accepted verbs (refusal lists them),
treats an unresolved `ent_…` as a dangling reference, still creates a
missing endpoint by name (reported as `created_endpoints`), ignores its
`confidence` argument, and commits in one transaction. The frozen
governance set: `go test ./distiller/ -run TestRelationGovernance`; the
driver rules on the real engine under `task test:alaya:ladybug`.

## The TUI

```
zbot tui [--session <id>]
```

The terminal view over the same contract as the web client (Bubbletea):
the **session list** on the left (Chat, Ward Bots with their sessions,
Research — grouped like the web sidebar), the selected session's **thread**
on the right (the recorded events first, one dim `── live ──` line at the
replay boundary, then the live events as they arrive — a frame that
arrives twice around the boundary renders once), and the **composer** at
the bottom. Keys: `↑`/`↓` or `k`/`j` move · `Enter` selects (in the
composer: sends) · `Tab`/`⇧Tab` cycle the focus (list → thread → composer)
· `i` focuses the composer · `Esc` leaves it (the draft is kept) · `n`
new research · `r` refresh · `q` or Ctrl-C quit (exit 0). The composer is
one line; the send goes through the streaming endpoint and the answer
streams into the thread; a typed failure (no provider, a busy session, a
missing model) renders inline as `✗ code: message`. The default model is
the catalog's first entry (the web picker's last-used model is not in the
contract — `chat.default-model` in the conformance manifest).


## The client conformance suite

"Same behavior" across web, desktop, CLI and future adapters is a TEST,
not a hope: every cross-client behavior is an id in
`contracts/conformance-scenarios.json`; the Go suite
(`daemon/apiconformance`) runs each id through the generated
client against the REAL daemon — built fresh, started in a throwaway home
(`ZBOT_HOME`, a fake `HOME`, a temp vault and cache, a free loopback port),
stopped afterwards; `cmd/zbot`'s tests run the same manifest and then the
commands end to end.

```
task test:conformance        # ZBOT_CONFORMANCE=1 go test ./apiconformance/ (daemon/) + ./cmd/zbot/ (agent-jk/)
```

It is opt-in (a plain `go test ./...` never pays for the build) and part of
`task verify`. Prerequisite: `task setup:alaya` once — the daemon's
embedded core loads its official `fts` extension from `~/.lbdb/`, which
the fixture copies into its fake HOME. Nothing under your `~/.zbot` or
`~/Documents` is written.

### Tagging a web test

Every manifest id that lists `web` must be tagged `@scenario:<id>` in at
least one Playwright test title, and every tag must name a manifest id —
`agent-jk/ui/tests/unit/conformance-coverage.test.ts` fails otherwise
(`pnpm test:unit`). Adding a scenario: add the id to the manifest, a
`Scenario` in `daemon/apiconformance/scenarios.go`, and the tag
on the Playwright title that covers it.

### Gaps

The manifest's `gaps` list names what the web client derives today that a
second client would have to copy, with the proposed contract fix — the
input to the next contract-first change. The CLI records them; it never
copies them.

## Connector lifecycle

Use `zbot connectors preview ACTION SCOPE TARGET` to get the affected scope and revision. Save that JSON for `zbot connectors apply OPERATION_ID PREVIEW_FILE`, and use `zbot connectors status OPERATION_ID` to inspect the result. The CLI reads the operator token from `ZBOT_API_TOKEN` and sends it only to the loopback daemon. [Connector operator guide](connector-workers.md#pause-disconnect-or-remove-a-connector)

Use `zbot connectors setup view`, `set`, and `secret` for descriptor-driven settings. The `link`, `complete`, `refresh`, and `revoke` commands exercise synthetic OAuth through the same local operator API. [Connector OAuth setup](connector-workers.md#configure-and-link-a-synthetic-oauth-account)
