---
id: openspec.changes.archive.2026-12-18-render-connector-settings.design
title: Render connector settings — design
type: change
area: openspec
status: archived
summary: The operator APIs already enforce a loopback peer and bearer token.
tags: [openspec, memory, providers, frontend]
updated: 2026-12-19
---
## Context

The operator APIs already enforce a loopback peer and bearer token. Setup reads are scoped by known app or connection ID. Existing lifecycle operations require an exact preview revision and a caller-generated operation ID.

## Goals / Non-Goals

- Give Settings a redacted inventory and use the same setup, OAuth, and lifecycle endpoints as the CLI.
- Leave registration and grant edits with the operator's existing registration workflow. Keep live provider rollout and installation outside this slice.

## Decisions

- Require an existing operator token in memory while the panel is open. Use the generated schema in the shared same-origin API client. Keep credentials and callback URLs out of browser persistence.
- Report observed manifest state for the current credential generation. An announcement records negotiation and carries no heartbeat guarantee. Display configured routing and action grants while distinguishing effective authority.
- Advertise only the deadline for a current unclaimed OAuth operation. The operator can complete it with the callback from their provider tab after Settings reopens. Keep the authorization URL and callback in transient form state.
- Use connection-scoped disable, disconnect, and purge previews. Connection reactivation uses an approved newer registration generation and credential. App resume remains an explicit operator CLI action. Apply the exact preview under a stable UI operation ID and look up that same ID after an interrupted response. The inventory exposes the latest recorded operation for a reopened panel.

## Risks / Trade-offs

- Provider status cannot be derived from a worker manifest. Keep account, event-source, and worker labels tied to the daemon's actual evidence.
- A stale preview or settings revision needs renewed inspection. Preserve current server-side authorization and conflict handling.
