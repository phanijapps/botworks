---
id: openspec.changes.archive.2026-12-18-configure-and-link-connector-accounts.design
title: Configure and link connector accounts — design
type: change
area: openspec
status: archived
summary: Operator-approved registration metadata declares typed fields and a synthetic OAuth profile.
tags: [openspec, connector, providers]
updated: 2026-12-19
---
## Design

Operator-approved registration metadata declares typed fields and a synthetic OAuth profile. The operator API validates declared values and never returns secret values. Ordinary settings and verified link metadata are stored in the connector ledger. Write-only credentials, PKCE verifiers, and token bundles live in the platform keyring under opaque per-home references. Staged references permit recoverable cleanup after pointer changes.

Each pending operation binds its one-use state, exact redirect URI, registration generation, current settings revision, and intended provider account. Karta verifies PKCE and provider identity through the synthetic endpoints. Each outbound step checks authority immediately before dispatch. A step already authorized may finish after a cutoff. The next step and the final link or refresh commit check authority again. Lifecycle cutoff and local revocation invalidate pending authority. A replacement refresh token moves the keyring reference atomically with the linked metadata.

The runtime intersects registered grants with the linked account's verified scopes. Legacy synthetic workers retain their registered behavior. Authorization and event-source readiness have distinct statuses. The CLI and future Settings consume the generated operator API.
