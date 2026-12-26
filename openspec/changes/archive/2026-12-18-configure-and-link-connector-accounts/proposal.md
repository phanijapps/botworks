---
id: openspec.changes.archive.2026-12-18-configure-and-link-connector-accounts.proposal
title: Configure and link connector accounts — proposal
type: change
area: openspec
status: archived
summary: Operators need to configure an app and link a verified provider account before enabling a live integration.
tags: [openspec, connector, hooks, providers]
updated: 2026-12-19
---
## Why

Operators need to configure an app and link a verified provider account before enabling a live integration.

## What Changes

- Expose shared setup descriptors, ordinary configuration, and redacted secret status to operator clients.
- Support authorization code with PKCE, reconnect, refresh, and revocation against a synthetic OAuth provider.
- Gate declared worker capabilities using the selected account's actual consent and keep event-source readiness separate.

## Capabilities

### New Capabilities

- `connector-account-setup` covers configuration, keyring-backed secret references, and synthetic account linking.

## Impact

The loopback operator API, CLI, registration metadata, and worker authorization change. Provider endpoints in this slice are literal loopback URLs. Live providers, webhook activation, and Settings rendering follow separately.
