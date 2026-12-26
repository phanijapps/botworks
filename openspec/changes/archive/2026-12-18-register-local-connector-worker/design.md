---
id: openspec.changes.archive.2026-12-18-register-local-connector-worker.design
title: Register local connector worker — design
type: change
area: openspec
status: archived
summary: The daemon currently starts a general HTTP server from its shared boot recipe.
tags: [openspec, connector, providers, contract]
updated: 2026-12-19
---
# Design

## Context

The daemon currently starts a general HTTP server from its shared boot recipe. Its guard accounts for an operator-selected wildcard bind, and the generated contract router mounts the existing daemon operations. The connector profile requires a dedicated local worker surface with scoped credentials. Both binaries already use the shared boot recipe. [Daemon boot](../../../../daemon/boot/boot.go) · [General request guard](../../../../daemon/server/guard.go) · [Connector Spec v1](../../../../docs/architecture/design/connector-spec-v1.md)

## Goals / Non-Goals

**Goals**

- Prove worker registration, independent authentication and revocation, and manifest negotiation through the headless and embedded product boot recipe.
- Produce a small contract-first delta that exposes two worker operations and accepts operator-provided synthetic records.

**Later slices**

- Event acceptance, goal dispatch, reply jobs, and reconciliation.
- Settings, provider credentials and OAuth, public callbacks, process supervision, and managed installation.

## Decisions

1. **A second server with an explicit route set.** Boot owns a separate opt-in listener on a literal loopback TCP address and shuts it down with the daemon. Its handler mounts only the two generated worker operations and returns a routing-level `404` for future connector paths and general daemon paths. The general server does not register worker operations. Use generated bindings from `contracts/openapi.yaml` for both surfaces. The existing generated router mounts all operations at once. Reuse its route-selection pattern to explicitly allowlist worker operations on the dedicated listener and exclude them on the general listener. If filtered generation is needed, use the same production source for both surfaces. An isolated router keeps the worker boundary independent of the general listener's wildcard setting.
2. **Operator-managed records and executable launch.** The configured Karta home owns a small validated registration snapshot under `config/connectors/`. The snapshot connects definition and descriptor, approved local executable and argument list, app, connection, route declarations, allowed capabilities and limits, and per-worker verifier records. Approval is explicit before anyone launches the process. The operator launches the recorded executable or runs the synthetic test script. Karta reads the launch record without executing it in this slice. The proposal uses a single coherent snapshot with atomic replacement so a revocation can take effect without waiting on several coordinated files.
3. **Separate credential grants and current authority checks.** Each worker gets an independently generated high-entropy opaque token. The approved local launcher provides it out of band. Persist only its verifier and stable nonsecret identifier under owner-restricted access. The worker may send its token only through the authorization header on the local listener. Compare verifiers in constant time, redact sensitive headers and verifier data, and emit only safe diagnostics. Use the committed snapshot for each authorization. If it is malformed or unreadable, return `503 unavailable` until valid authority is available. Revocation removes one verifier. Disable invalidates all verifiers under the connection's generation. At manifest commit, revalidate the current credential and connection generation and intersect with the then-current grants. Subsequent reads always enforce the current snapshot. [HTTP authentication](https://www.rfc-editor.org/rfc/rfc9110.html#section-11.6) · [Secret lifecycle guidance](https://cheatsheetseries.owasp.org/cheatsheets/Secrets_Management_Cheat_Sheet.html)
4. **Negotiate on behalf of the authenticated worker.** Begin with empty effective sets, then intersect the validated manifest with that worker's connection grants. Key negotiation by credential identity and grant generation so one worker cannot alter its sibling's effective set. An operator grant reduction takes effect on the next worker request. This milestone can store negotiations in process and require a re-announcement after daemon restart. Registration records and revocations remain durable. Advertised limits come from explicit local configuration, with the approved fixture values used for conformance. Negotiation describes permissions for subsequent slices. Event and job paths enter the runtime when their own changes land.
5. **Persist observed grant history.** Keep daemon-owned generation history and retired verifier identities in an owner-restricted file beside the operator snapshot. Apply valid snapshots at listener startup and during authorization. Persistence is the commit point for an observed disable or revocation. Refuse rollback of an observed generation, re-enablement under its previous active generation, or reactivation of an observed retired verifier.

## Risks / Trade-offs

- **General server route leakage.** Exercise both listener route trees with a wildcard general bind, unknown routes, and cross-listener credentials. Validate the bound worker address before serving and never derive it from headers or the general bind.
- **Partially written or stale registration.** Treat a registration as a complete revision. Validate ownership, schema and references and require atomic replacement. Test overlap between manifest submission and operator revocation. Fail closed if the current revision cannot authorize a request.
- **Trusted local process boundary.** The approved profile assumes the operator trusts the worker and local host. The general listener continues to enforce its existing host policy. A trusted local process can independently reach general endpoints that policy permits, regardless of its worker token. Live provider credentials and external data egress require later deployment decisions.

## Migration Plan

Existing homes have the connector listener off. Opt in with a dedicated loopback address and explicit local registration records. To roll back, remove listener enablement and restart the daemon. The registration files are local and can be retained for an intentional re-enable with fresh grants when needed.
