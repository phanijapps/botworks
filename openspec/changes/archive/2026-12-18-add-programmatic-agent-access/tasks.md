---
id: openspec.changes.archive.2026-12-18-add-programmatic-agent-access.tasks
title: Add programmatic agent access — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Add the loopback and OpenSSH setup to the operator documentation.
tags: [openspec, session, timeline, contract]
updated: 2026-12-19
---
# Tasks

## 1. Operator access and protocol choice

- [x] 1.1 Add the loopback and OpenSSH setup to the operator documentation. Exercise the documented steps on a test host from a separate client. Confirm the embedded UI, `/healthz`, and session SSE work through the tunnel and direct access to port 8787 fails.
- [x] 1.2 Check the [draft ACP v1 profile](acp-draft.md) against the daemon's workspace contract. If the daemon cannot honor ACP's `cwd`, verify the chosen JSON-RPC fallback with an independent subprocess client and document the supported operations and framing.

## 2. Recoverable goals through the daemon

- [x] 2.1 Specify keyed submission and receipt lookup in `contracts/openapi.yaml` before implementing handlers. Define session and submission identity, admission versus terminal outcomes, unavailable status, and changed-input conflicts. Run `task codegen` and check that repeating it produces zero drift.
- [x] 2.2 Implement durable admission through the existing goal path and session lease. Prove identical and concurrent retries admit one run, changed input conflicts, a rejected request remains distinguishable, and a transient pre-admission failure can be retried.
- [x] 2.3 Implement receipt lookup, terminal result and partial output recovery, and restart reconciliation. Verify an older receipt stays correct after a later goal, an interrupted attempt is never replayed automatically, and deletion of an eligible session removes its receipts. Verify run events still reach the Timeline and stale cancellation cannot affect a later attempt.

## 3. Bidirectional stdio

- [x] 3.1 Add the `zbot` stdio command over the generated HTTP client and session SSE. Verify protocol-only stdout, diagnostic stderr, request correlation while progress streams, and a clear error when the daemon lacks the required capability. Update the CLI guide with local and non-PTY SSH invocation and a retry example.
- [x] 3.2 Drive the CLI from Python against the real product in a temporary Karta home and a scripted loopback model. Drop the first connection without reading acceptance, reconnect, repeat the same submission ID, and confirm the same result and one admitted attempt. Cover explicit cancellation separately.

## 4. Integrated verification

- [x] 4.1 Run `task test:daemon`, `task test:engines`, `task test:cli`, `task test:conformance`, and `task test:conformance:product` after the final implementation edits. Update the product and security documentation for the supported access paths, and add package `AGENTS.md` files for any new Go packages.
- [x] 4.2 Run the repository's read-only `zbot-reviewer` review, resolve findings as required by `AGENTS.md`, and run `task verify` after the final edits.
