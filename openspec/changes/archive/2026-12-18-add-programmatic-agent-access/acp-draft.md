---
id: openspec.changes.archive.2026-12-18-add-programmatic-agent-access.acp-draft
title: Add programmatic agent access — acp-draft
type: change
area: openspec
status: archived
summary: This is the proposed stdio protocol for programmatic agent access.
tags: [openspec, wards, prompts, session]
updated: 2026-12-19
---
# Draft ACP v1 specification for Karta

This is the proposed stdio protocol for [programmatic agent access](specs/programmatic-agent-access/spec.md). The interoperability check in [the implementation plan](tasks.md) determines whether this draft becomes the shipped protocol. Method names under `com.example` are placeholders for a namespace the project controls.

## Transport and trust

The proposed command is `zbot acp`. The client starts it as a subprocess or through `ssh -T` under a trusted operator account. It exchanges one UTF-8 JSON-RPC 2.0 message per line over stdin/stdout, with diagnostics on stderr. Reads and writes proceed independently. The adapter calls the already running Karta daemon through its generated HTTP/SSE client. Closing the transport detaches the client from accepted work. [ACP stdio transport](https://agentclientprotocol.com/protocol/v1/transports) · [Karta security model](../../../../docs/architecture/security.md)

## Standard ACP methods

| Method | Behavior |
| --- | --- |
| `initialize` | Negotiate ACP v1. Advertise `loadSession`, the supported text input, and recovery extension version `1` in `agentCapabilities._meta`. Advertise capabilities supported by the connected daemon and adapter. |
| `session/new` | Create a research session through Karta. Accept an absolute `cwd` on the daemon host when it matches a workspace the daemon can authorize and use as the effective working directory. Require `mcpServers: []` for this profile. Reject an unsupported path or a nonempty server list before creating a session. |
| `session/load` | Attach to an existing research session, validate its workspace and server list, and replay its conversation in order through `session/update` before returning. Use the existing session ID. |
| `session/prompt` | Submit a text goal in an attached session. Stream supported progress and result updates, then return the ACP stop reason when the run settles. Report failed or interrupted execution as a structured error if there is no corresponding ACP stop reason. |
| `session/update` | Project persisted messages and supported progress to ACP updates. Use stable message identifiers for replay. When an update maps to a persisted Timeline event, include its original event ID in extension metadata. The existing HTTP/SSE stream remains the full Timeline feed. |
| `session/cancel` | Cancel the pending prompt associated with this connection and session. The adapter passes the attempt identity to Karta's guarded cancellation path and reports `cancelled` on the pending prompt once the daemon records cancellation. |

For a remote subprocess, the `cwd` refers to the remote host. The adapter must prove the daemon actually honors the accepted directory. It must reject an incompatible request before work starts. Workspace access and configured tools follow the daemon's agent and ward policies. Client-side file and terminal callbacks, client-supplied MCP servers, and non-text prompt blocks are outside this profile. [ACP session setup and working directory](https://agentclientprotocol.com/protocol/v1/session-setup) · [ACP prompt lifecycle](https://agentclientprotocol.com/protocol/v1/prompt-turn)

## Karta recovery extension

Clients discover `com.example/karta/recoverableGoals` in `agentCapabilities._meta`. The capability value is `{"version":1}`. Standard clients can send text prompts without the extension. Karta generates a submission ID for these prompts, and retry across a lost response requires a client-supplied ID. [ACP extension rules](https://agentclientprotocol.com/protocol/v1/extensibility)

| Operation | Draft wire contract |
| --- | --- |
| Keyed prompt | Add `_meta["com.example/karta/recoverableGoals"].submissionId` to `session/prompt`. The client keeps this ID and the input before sending. The daemon scopes it to the session and distinguishes attempts from the root execution row shared by subsequent turns. |
| `_com.example/karta/getSubmission` | Takes `sessionId` and `submissionId`. Returns `sessionId`, `submissionId`, `runId`, and `status`, plus a persisted `result` or failure details when available. It can be called during an outstanding prompt or after reconnect. |
| `_com.example/karta/cancelSubmission` | Takes `sessionId`, `submissionId`, and the receipt's `runId`. Requests cancellation of that attempt and lets the client read its settled status through `getSubmission`. A stale identity cannot cancel a newer attempt. |

Receipt states are `accepted`, `running`, `completed`, `failed`, `cancelled`, and `interrupted`. A result may be partial after failure or interruption. Return a distinct machine-readable error for a missing receipt, reuse of a submission ID with changed input, a busy session, and a stale cancellation. The JSON-RPC `id` correlates messages on the current connection. The `submissionId` correlates durable work across connections.

On reconnect, initialize and load the same session. Look up the known submission ID to recover its result or current status. If the receipt is missing, repeat the same prompt and key. Repeating the keyed prompt while the run is live attaches to the original attempt. Repeating it after settlement returns the existing outcome. Neither path starts another attempt. After a daemon restart an interrupted attempt remains queryable with any persisted partial output.

The example shows a prompt, a concurrent lookup, and the lookup response.

```jsonl
{"jsonrpc":"2.0","id":2,"method":"session/prompt","params":{"sessionId":"s-123","prompt":[{"type":"text","text":"Summarize the open items."}],"_meta":{"com.example/karta/recoverableGoals":{"submissionId":"client-001"}}}}
{"jsonrpc":"2.0","id":3,"method":"_com.example/karta/getSubmission","params":{"sessionId":"s-123","submissionId":"client-001"}}
{"jsonrpc":"2.0","id":3,"result":{"sessionId":"s-123","submissionId":"client-001","runId":"run-456","status":"running"}}
```

## Acceptance checks

- An independent ACP client with `mcpServers: []` can initialize, create or load a session, send a text prompt, receive updates, and cancel. Verify a relative-path operation resolves against the accepted `cwd` and an incompatible workspace is rejected.
- A Python client receives a lookup response while a prompt is still running. After a disconnect before acknowledgment, it can recover the same attempt, replay persisted progress, and retrieve the result without starting duplicate work.
- A later run can reuse the session without changing an earlier receipt. Cancelling with the earlier run ID leaves the later run active. A daemon restart reports the interrupted attempt and any persisted output.
