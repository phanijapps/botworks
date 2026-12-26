---
id: openspec.changes.archive.2026-12-18-add-programmatic-agent-access.design
title: Add programmatic agent access — design
type: change
area: openspec
status: archived
summary: The existing goal handler starts an engine run under the session lease.
tags: [openspec, connector, wards, providers]
updated: 2026-12-19
---
# Design

## Context

The existing goal handler starts an engine run under the session lease. Once admitted, the run already outlives the HTTP request. The session SSE route replays persisted Timeline events and then streams live updates. The general API assumes local trust. The session's root execution row is reopened for later turns, so it cannot identify the result of an individual submission. [Goal handler](../../../../daemon/server/engine_handlers.go) · [Session identity](../../../../engines/einohand/lib/store/session_ensure.go) · [Event stream](../../../../daemon/server/events_handlers.go) · [Security model](../../../../docs/architecture/security.md)

## Goals / Non-Goals

**Goals**

- Use the same daemon, sessions, run policies, and Timeline from the browser, CLI, and external client.
- Make one text goal submission safe to observe and retry across a dropped client connection.

**Non-Goals**

- Connector registration, provider credentials, external event routing, outbound delivery, and broker integrations belong to later proposals.
- This milestone offers trusted operator access and text goals. Public API access, tenant isolation, and additional input types are outside its scope.

## Decisions

### Use OpenSSH for remote access

Document the tunnel from a client loopback port to the daemon's `127.0.0.1:8787` on the remote host. Verify `/healthz`, the embedded UI, a session event stream, and direct-port reachability. Treat a key allowed to tunnel to this API as an operator key. A separate SSH listener in Karta would duplicate host authentication and administration. The optional non-PTY SSH invocation of the stdio CLI uses the same trusted host access. [OpenSSH forwarding](https://man.openbsd.org/ssh.1)

### Keep stdio at the CLI boundary

The `zbot` CLI adapter calls the generated daemon client. It handles independent reads and writes, HTTP/SSE conversion, and protocol negotiation. Launching or restarting the adapter opens a connection to an existing daemon. Session creation and attachment use the existing research session rules. Agent and ward policy continue to determine run permissions and location.

Use version 1 of Karta's newline-delimited JSON-RPC protocol for this milestone. The current session API rejects a client-supplied `cwd`. The engine derives its working directory from the agent or ward, and honoring ACP's directory contract needs a daemon-backed workspace policy. The fallback works with the existing session rules, and the ACP profile stays a draft. [Draft ACP specification](acp-draft.md) · [CLI protocol](../../../../docs/development/cli.md#programmatic-stdio)

### Make submission identity and outcome daemon-owned

Start in `contracts/openapi.yaml`. Add keyed submit and read operations for an existing research session. Restrict these operations to connections from the loopback interface. Reuse the goal admission path, per-session lease, guarded cancellation, and session event stream. A receipt identifies the session, client submission, and individual run. It exposes admission or terminal status and references any persisted result. Store it in the conversation database and remove it with the session. Keep best-effort live progress separate from the durable outcome.

Use a unique key per session and a digest of the validated goal and caller-supplied execution options. Compare the original normalized request before resolving changing defaults. A duplicate returns the original receipt even if the session is busy. A key reused with different input conflicts. Acquire admission through the regular session lease and commit the receipt and its attempt identity before execution can begin. A transient refusal before admission leaves the key available for retry. Keep the receipt bound to a per-attempt identifier and the attempt's persisted result or transcript range. Preserve those references when the engine reopens the session's root execution row for later work.

Use the existing durable Timeline for replay with its event IDs. Reconnect may replay a session's stored history and discard IDs already seen. Use the receipt to identify the submitted run and its outcome so unrelated session events cannot be mistaken for its result. Reconcile interrupted admissions alongside startup orphan handling where applicable. A daemon restart may interrupt a run, and the receipt must preserve that fact and any persisted partial output. Recovery never starts the same work again. [Timeline event delivery](../../../../daemon/server/events_handlers.go) · [Daemon startup reconciliation](../../../../engines/einohand/lib/store/daemon_lifetime.go)

## Risks / Trade-offs

- **An acknowledged submission can lose its client.** Bind run ownership to the daemon. Closing stdio only ends observation. Explicit cancellation uses the active attempt identity, and the status settles when the attempt does.
- **A slow reader can miss live frames.** Bound buffers and allow reattachment. Clients use the durable receipt and persisted Timeline to recover. Transient deltas can disappear when a connection drops.
- **A later turn can overwrite the session-level status.** Verify that an earlier receipt still resolves to its own final status and output after another run starts or finishes.

## Migration Plan

Land the additive HTTP contract and database migration before the CLI adapter. Existing API clients need no migration. Deploy the CLI with the matching daemon and report a version or capability mismatch when the daemon lacks the new operations. Apply the loopback configuration through the operator's normal deployment process and keep independent host access available while checking the tunnel. A rollback can disable the new CLI entry point and return to the existing HTTP workflow.
