---
id: openspec.changes.archive.2026-12-18-add-programmatic-agent-access.proposal
title: Add programmatic agent access — proposal
type: change
area: openspec
status: archived
summary: An external program needs to submit work to Karta, receive progress and results, and recover when its connection drops.
tags: [openspec, connector, hooks, providers]
updated: 2026-12-19
---
# Proposal

## Why

An external program needs to submit work to Karta, receive progress and results, and recover when its connection drops. Proving these behaviors before building connectors gives future integrations a stable way to start and observe work.

## What Changes

- Document how a trusted operator reaches the existing UI, HTTP API, and SSE through OpenSSH on port 22 with the daemon bound to loopback.
- Add a bidirectional stdio mode to the `zbot` CLI for a text-only goal run. It creates or attaches to a session, submits work, streams progress, retrieves the result, and requests cancellation. Evaluate the [draft Agent Client Protocol profile](acp-draft.md) as the stdio wire format.
- Give the daemon durable ownership of accepted submissions. A client can reconnect and safely repeat a submission when it loses the acknowledgment.
- Prove the interface with a Python client and a scripted local model. Provider integrations, outbound actions, webhooks, and message brokers are future work.

## Capabilities

### New Capabilities

- `programmatic-agent-access` covers trusted SSH access, bidirectional stdio, and recoverable goal submissions.

### Modified Capabilities

## Impact

The daemon HTTP/SSE contract remains in `contracts/openapi.yaml`. Expected changes cover the generated clients, goal admission and local persistence, `agent-jk/cmd/zbot`, and operator documentation. The stdio client uses the same daemon that serves the UI. OpenSSH owns port 22. Existing installations opt in by configuring their own SSH access and loopback bind.
