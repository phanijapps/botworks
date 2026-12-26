---
id: openspec.changes.archive.2026-12-18-register-local-connector-worker.specs.connector-worker-registration.spec
title: Connector worker registration — spec
type: change
area: openspec
status: archived
summary: Let an operator authorize a trusted local connector worker for one configured account and verify its negotiated capabilities before enabling event or reply handling.
tags: [openspec, connector, frontend]
updated: 2026-12-19
---
# Connector worker registration

## Purpose

Let an operator authorize a trusted local connector worker for one configured account and verify its negotiated capabilities before enabling event or reply handling.

## ADDED Requirements

### Requirement: Dedicated worker listener

Karta SHALL serve the enabled connector worker operations on a dedicated, opt-in listener bound to a literal loopback address. That listener SHALL expose only the worker operations enabled by this change. Connector operations SHALL be absent from the general daemon listener.

#### Scenario: Connector worker surface is disabled by default

- **WHEN** the daemon starts without explicit connector listener configuration
- **THEN** it does not start a worker listener

#### Scenario: One listener cannot reach the other listener's routes

- **WHEN** a client calls a connector operation through the general daemon listener or a general daemon API operation through the worker listener
- **THEN** the requested operation is unavailable on that listener, regardless of whether the general listener binds to loopback or a wildcard

#### Scenario: Invalid connector bind is refused

- **WHEN** the operator configures the worker listener with a wildcard, non-loopback IP, hostname, or occupied port
- **THEN** Karta reports the local connector listener failure without exposing worker routes through another listener

### Requirement: Explicit operator registration

Karta SHALL load only operator-approved connector definitions, apps, connections, launch records, and route declarations. It SHALL validate the references and limits before serving the registration. A worker SHALL have no means to create or alter those records through its runtime API.

#### Scenario: Read a registered worker connection

- **WHEN** the operator has registered a definition, app, approved launch record, connection, and worker credential
- **AND** the worker calls `GET /api/connectors/v1/self` with that credential
- **THEN** Karta returns the credential's connection ID, protocol major, effective capabilities, and configured limits without returning secret material

#### Scenario: Reject an invalid registration

- **WHEN** the configured connection references a missing or unapproved definition, app, or launch record
- **THEN** Karta rejects the registration and issues no worker authority from it

### Requirement: Connection-scoped authentication

Karta SHALL authenticate every worker request with a local worker bearer credential bound to one connection and grant generation. The worker credential SHALL grant no operator access. Karta SHALL reject missing, invalid, and hard-revoked credentials with `401 unauthenticated` and the approved bearer challenge.

#### Scenario: A credential cannot select a different connection

- **WHEN** a worker authenticates with connection A's credential and sends a manifest containing a claimed connection B identity
- **THEN** Karta rejects the unsupported field and leaves connection B's registration and effective capabilities unchanged

#### Scenario: General daemon credential has no worker authority

- **WHEN** a client sends the general daemon API token to the worker listener
- **THEN** Karta returns `401 unauthenticated` with the worker bearer challenge

### Requirement: Bounded capability negotiation

Karta SHALL validate each manifest against the Connector Spec v1. The effective set SHALL include only capabilities declared by the worker and granted to the connection by the operator. A rejected submission SHALL preserve prior negotiation. Identical submissions by the same worker SHALL produce the same effective set under the same grant generation.

#### Scenario: Discover a fresh worker before negotiation

- **WHEN** a newly registered worker calls `GET /api/connectors/v1/self` before publishing its first manifest
- **THEN** Karta returns its identity and limits with empty effective capability sets

#### Scenario: Manifest requests a capability outside its grants

- **WHEN** a v1 worker declares both event types and a reply kind but the operator grants only `message.received`
- **THEN** Karta returns `200` with only `message.received` and an empty job kinds list
- **AND** `GET /api/connectors/v1/self` reports that same effective capability set to the worker

#### Scenario: Incompatible major leaves negotiation unchanged

- **WHEN** a worker submits an otherwise valid manifest for another major version
- **THEN** Karta returns `409 unsupported_version` and preserves the previous negotiated state

#### Scenario: Attempt to use future operations

- **WHEN** a registered worker sends a request to an event or job operation
- **THEN** the worker listener returns a routing-level `404` even if that worker negotiated a related capability

### Requirement: Disable and revocation

Karta SHALL apply valid registration snapshots at worker listener startup and during worker authorization. A disable or revocation commits when Karta persists the observed transition. Applied transitions SHALL survive restart. A re-enabled connection SHALL require a grant generation newer than its previous active generation.

#### Scenario: Revoke one credential

- **WHEN** the operator commits revocation of one worker credential
- **THEN** that credential's next request returns `401 unauthenticated`
- **AND** unrelated credentials, including another authorized worker on the same connection, retain their own authority

#### Scenario: Apply a pending revocation at startup

- **WHEN** the operator replaces the local registration snapshot while the daemon is stopped and then starts the worker listener with that snapshot
- **THEN** Karta applies the revocation before the first worker request
- **AND** later attempts to restore the retired verifier fail closed

#### Scenario: Revoke a worker before manifest commit

- **WHEN** an independent credential revocation commits before that worker's in-flight manifest update
- **THEN** the manifest update fails with `401 unauthenticated` without publishing new capabilities

#### Scenario: Registration authority is temporarily unreadable

- **WHEN** the daemon cannot load a valid committed registration snapshot
- **THEN** worker operations fail closed with `503 unavailable`

#### Scenario: Disable a connection

- **WHEN** the operator commits a disable for connection A
- **THEN** all worker credentials in that connection's revoked generation lose access
- **AND** connection B, including an account under the same app, remains available

### Requirement: Language-independent registration proof

The registration capability SHALL be verifiable by independent workers using the same approved local HTTP wire contract.

#### Scenario: Python and Node workers register separately

- **WHEN** a trusted Python worker and a trusted Node worker present credentials for separate synthetic connections
- **THEN** both discover their own identity and limits and negotiate their own capabilities using the same request and response shapes
- **AND** neither worker can read or negotiate under the other's identity
