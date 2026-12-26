---
id: openspec.changes.archive.2026-12-18-register-local-connector-worker.tasks
title: Register local connector worker — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Add only GET /api/connectors/v1/self and PUT /api/connectors/v1/manifest from the approved profile to contracts/openapi.yaml.
tags: [openspec, connector, contract, frontend]
updated: 2026-12-19
---
# Tasks

## 1. Adopt the registration contract

- [x] 1.1 Add only `GET /api/connectors/v1/self` and `PUT /api/connectors/v1/manifest` from the approved profile to `contracts/openapi.yaml`. Declare the worker listener and credential scope, then run `task codegen` and check generated bindings and the HTTP response shapes against the Slice 0 fixtures.

## 2. Establish the local worker boundary

- [x] 2.1 Add opt-in boot and graceful shutdown for the dedicated literal loopback listener. Verify disabled boot, bad or occupied bind, clean shutdown, and cross-listener route isolation even when the general server binds to a wildcard.
- [x] 2.2 Load and validate local operator registration records, explicit limits, and independently scoped verifier records. Document launch, provisioning, and file ownership for synthetic workers. Test invalid references, malformed revisions, independent revocation, disable, and restart without revived authority.
- [x] 2.3 Enforce local credential authentication and expose `/self`. Cover credential scope, the bearer challenge, general API token rejection, and safe responses and logs. Add package-level `AGENTS.md` if implementation introduces a package.

## 3. Negotiate and prove worker registration

- [x] 3.1 Add bounded manifest decoding and grant intersection. Verify idempotent replay, incompatible versions, unknown and duplicate fields, per-worker isolation, and a manifest racing revocation. Document re-announcement and availability after daemon restart.
- [x] 3.2 Drive a fresh daemon with independent Node and Python synthetic workers. Assert separate identities, effective grants and limits, and continued operation for valid workers after a sibling credential is revoked. Check that event and job paths are unavailable.
- [x] 3.3 Run daemon tests, headless and product conformance, and `task verify`. Obtain the required read-only review and resolve its blocking findings before marking the implementation complete.
