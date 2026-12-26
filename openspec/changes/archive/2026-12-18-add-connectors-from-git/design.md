---
id: openspec.changes.archive.2026-12-18-add-connectors-from-git.design
title: Add connectors from git — design
type: change
area: openspec
status: archived
summary: Connector setup currently depends on an operator-created registration.
tags: [openspec, memory, connector, hooks]
updated: 2026-12-19
---
## Context

Connector setup currently depends on an operator-created registration. The desktop already starts and owns its product daemon. Use that relationship to authorize the local Connector page without exposing the general API token to the WebView.

## Goals / Non-Goals

- Add a Git URL in the primary Connectors page and confirm a reviewable immutable commit.
- Stage HTTPS Git repositories without hooks, submodules, dependency installation, or checkout filters. Extract bounded regular files through the local daemon.
- Defer worker activation and version changes. Keep connection setup available for the newly registered, disabled package.

## Decisions

The desktop passes a one-use, connector-scoped bootstrap value at process start and supplies it through the initial page URL fragment. The SPA consumes the fragment before navigation. The daemon exchanges it on an origin-checked loopback request for a connector-only credential passed in a dedicated header. The SPA retains it in origin-scoped session storage. CLI operator authentication retains its existing guard.

A package uses a repository-root `connector.json` declaring ID, version, runtime, relative entrypoint, setup descriptor, and event or job capability names. Review resolves the commit and retains the staged content briefly. Add verifies the review identity, installs under the active Karta home, and atomically replaces the registration without overwriting an existing connector ID. No install script or package code is executed.

## Risks / Trade-offs

A registered connector package is available for setup before activation. The import does not provision provider permissions or give a worker an active lease. Installer I/O stays bounded and URL errors report safe messages.

A local ZIP uses the same descriptor at its root. The loopback API receives only the selected file bytes, applies compressed and expanded size limits, validates paths and file types, and stages the package in memory. SHA-256 identifies the original ZIP and binds approval to the reviewed files. Provenance carries the digest. The original file stays untouched. Existing connector IDs are reserved across both sources.

Managed activation is explicitly approved for local read-only action packages without provider setup. The desktop install confirmation can include this approval and defaults to it for eligible packages. The operator selects an agent and scope, and the daemon starts the trusted Unix process group with a fresh worker credential on stdin. Manifest negotiation confirms readiness. Newly imported packages record a file-tree digest; older imports disclose that installed files are being approved. Worker exit and shutdown revoke scoped grants and fresh activation is required after restart.
