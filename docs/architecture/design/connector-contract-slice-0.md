---
id: docs.architecture.design.connector-contract-slice-0
title: Slice 0 — Connector runtime contract review
type: design
area: architecture
status: active
summary: The Slice 0 review of the connector runtime contract: what was approved — the loopback boundary, connection-scoped credentials and the rest — and why.
tags: [reference, connector, hooks, providers, session, contract]
updated: 2026-12-19
---
# Slice 0 — Connector runtime contract review

**Status** — Approved for the synthetic-provider milestone. Approval covers the dedicated loopback boundary, connection-scoped credentials, the lead-agent routing model, and single-attempt inbound submission. [Karta Connector Spec v1](connector-spec-v1.md) records the approved wire profile, schemas, and conformance fixtures. The [first OpenSpec change](../../../openspec/changes/archive/2026-12-18-register-local-connector-worker/proposal.md) covers worker registration and adopts the corresponding HTTP operations.

## Target

Define enough of the protocol that two independent workers can agree on the same inputs, responses, authority, and recovery behavior before the daemon implementation begins. The first profile covers local trusted workers, inbound text and resource events, and one final text reply to the original conversation. A synthetic provider is enough to review it. OAuth, public webhook receivers, agent-callable actions, Settings, managed installation, and automatic inbound retries remain separate implementation slices.

## Approved wire profile

| Area | Behavior to freeze |
| --- | --- |
| Transport and authentication | JSON on a local, connector-scoped HTTP surface under the candidate prefix `/api/connectors/v1`. Authenticate a worker as exactly one configured `connection_id`. Caller-supplied provider account IDs identify event context and never grant authority. Connector credentials grant no operator API access. |
| Discovery | `GET /self` returns the authenticated connection, effective version, limits, and grants. `PUT /manifest` reports the worker's supported event types and job kinds. Karta intersects them with operator policy. An unsupported version or missing required capability cannot activate a route. |
| Inbound | `PUT /events/{event_id}` takes a normalized `message.received` or `resource.changed` and returns `202` after the event and dispatch obligation are durable. A verified self-echo can settle with a durable `ignored` receipt and `200`, with no dispatch obligation. Identical duplicates return `200` with the existing receipt. Changed input under the same ID returns `409 idempotency_conflict`. `GET /events/{event_id}` resolves the existing disposition. |
| Routing | The operator's allowed route binds the event to one Karta lead agent and session before acceptance. The lead can delegate through existing Karta policy. Hold the original origin and routing decision. Provider content cannot change the route. A resource event can run without creating a reply job. |
| Delivery | `POST /jobs/claim`, `POST /jobs/{job_id}/begin`, `PUT /jobs/{job_id}/result`, and `GET /jobs/{job_id}` control the worker's attempt. A claim allocates one lease. `begin` is the persisted authority check immediately before an external effect. One successful run can create at most one final reply job for the event. |
| Reconciliation | An execute lease and a reconciliation lease grant different operations. `PUT /jobs/{job_id}/reconciliation` can settle an uncertain outcome or authorize requeue with sufficient provider evidence. A reconciliation lease grants no right to send. |
| Errors | Each application error has a stable `code` and operator-safe detail. Define the exact status and code pairs for schema rejection, unauthorized or forbidden requests, unknown or cross-account resources, conflicting identity reuse, stale leases, size limits, backpressure, and temporary unavailability. Use `404` for a worker's read of another account's resource. |

The fixture set should define exact path IDs, required fields, optional fields, schemas, and status codes for each operation above. Treat opaque IDs as strings, including provider IDs that do not fit a typical JavaScript integer. Freeze handling of unknown fields and canonical equality. The proposed equality rule compares the normalized typed payload, ignores JSON object key order and transport metadata, and preserves semantically relevant field values. Define any normalization or defaulting before comparing a request with its receipt.

## Recovery rules

- **Before inbound acceptance.** A dropped or rejected submission has no delivery guarantee. An automatic connector-side retry loop is outside this profile. If the response is lost, the worker can look up the original event ID to see whether Karta accepted it. Karta recognizes incidental duplicates with that same ID.
- **After inbound acceptance.** A daemon restart must recover or surface the accepted event's dispatch obligation. Derive the same Karta goal submission key every time. If a goal was admitted, use its receipt to recover its disposition. A previously admitted interrupted run does not start again automatically. [Existing keyed goal API](../../../contracts/openapi.yaml)
- **Before an external effect.** `claim_id` associates a retry with the original claim. A lost successful claim response returns the same lease while it is valid. A fresh poll uses a fresh ID. A lease that expires before `begin` can be safely reclaimed. After disable or revocation, Karta refuses new `begin` authorizations on that connection's revoked generation.
- **After `begin`.** A missing result leaves the effect uncertain. The worker must receive `begin` confirmation before calling the provider, and replaying `begin` does not authorize a second provider call. A new worker cannot assume that a prior attempt never reached the provider. The first profile needs authoritative reconciliation before a new send. Recovery based on a provider idempotency key alone is a later profile.
- **After result commit.** If the result response is lost, repeating an identical result returns the original acknowledgment within the retention window. A conflicting result or stale lease cannot overwrite the terminal outcome. If the outcome cannot be verified, it stays `unknown` and is visible to the operator.

The state fixtures must distinguish a receipt's state from a job's state. For example, an event can be `completed` while its reply is `unknown`. Record the legal transitions and their authority for both resources, including cancellation or hold behavior at the disable cutoff. A successful result report, a valid lease, and a provider send are separate facts.

## Outputs and decisions

| Output | Review requirement |
| --- | --- |
| **Karta Connector Spec v1** | A language-agnostic developer contract with normative requirements, version and compatibility rules, a machine-readable HTTP profile and payload schemas, and a stable error catalog. It defines account identity, setup and runtime authority, event and job state transitions, and failure and recovery guarantees. It specifies which setup and lifecycle metadata belong to v1 and marks later capabilities and transports as future profiles. |
| Conformance fixtures | Ship canonical request, response, and state-transition examples with the spec. Record durable boundaries, retry and conflict responses, authorized principals, and the cutoff at which a result becomes uncertain. Include denied transitions needed by the first runtime slices. |
| **Companion HTML slide deck** | An offline-readable walkthrough for connector authors and operators. Cover the language-agnostic worker boundary, a message round trip, the Strava webhook example, setup and credentials, failure and recovery, and disable through uninstall. Label planned capabilities and keep examples aligned with the normative spec. [Draft deck](../../ux/mockups/concepts/connector-overview.html) |
| Limits and availability decisions | Use explicit synthetic limits and a controllable fixture clock. The approved profile requires discoverable limits. Set and review live-provider thresholds before enabling live providers. |
| Deployment decisions | Choose the local listener boundary, credential provisioning and revocation, and durable storage ownership. Record the authorization and policy needed before live provider credentials, public callbacks, or external data delivery can be enabled. |

The first profile rejects ambiguous route matches. A later priority rule needs fixtures proving it selects one authorized route and preserves that decision across retries and config edits.

## Standards profile

| Standard | How the Connector Spec uses it |
| --- | --- |
| [IETF BCP 14](https://www.rfc-editor.org/info/bcp14/) | Use uppercase `MUST`, `SHOULD`, and `MAY` with their defined meanings in normative requirements. Label examples and rationale separately. |
| [OpenAPI 3.1](https://spec.openapis.org/oas/v3.1.0.html) and [HTTP Semantics, RFC 9110](https://www.rfc-editor.org/rfc/rfc9110.html) | Describe the local HTTP binding with the OpenAPI version already used by the daemon. Define methods, status codes, headers, and the conditions under which a repeated operation is safe. Each implementation change incorporates its approved operations into [the production OpenAPI contract](../../../contracts/openapi.yaml). |
| [JSON Schema Draft 2020-12](https://json-schema.org/draft/2020-12) | Pin the schema dialect and validate events, receipts, jobs, manifests, and declarative setup metadata. Run canonical fixtures against the applicable schemas in two independent language runtimes. |
| [Problem Details, RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html) | The approved profile uses `application/problem+json`, with a stable problem `type`, safe human-readable `detail`, and Karta's machine-readable `code` extension. |
| [CloudEvents 1.0.2](https://github.com/cloudevents/spec/blob/v1.0.2/cloudevents/spec.md) and [OAuth 2.0 Security BCP, RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html) | Evaluate CloudEvents when defining a broker or interoperability profile. Use the OAuth security BCP when specifying live account authorization. Record the applicability of each standard before claiming conformance to it. |

## Minimum conformance scenarios

| Case | Expected result |
| --- | --- |
| Same normalized message delivered twice after the first response is lost | Same receipt, one goal admission, and at most one final reply job. A changed payload with the same ID fails with `idempotency_conflict`. |
| Two accounts or topics reuse the same raw provider IDs | Separate routing and receipts. The wrong account's credential cannot read the receipt or claim the job. |
| Event is refused before durable acceptance, or a worker loses the acceptance response | Refusal never returns an accepted receipt. A lost response can be resolved by lookup. The connector performs no automatic inbound resubmission. |
| Karta crashes after admitting the goal and before attaching the run ID to the event receipt | Recovery uses the existing keyed submission and records the original run. No second run is admitted. |
| Worker crashes before `begin` | Another worker can reclaim the job. The stale lease cannot begin or report an outcome for the new attempt. |
| Provider sends the reply, then the worker crashes before reporting the result | Job remains `unknown` until reconciled. Evidence of delivery settles it without a second send. Missing evidence does not requeue it. |
| Disable or revoke races with an execute lease | No new `begin` can be authorized after the cutoff. A previously authorized attempt can still reach the provider and may settle during the allowed drain or remain `unknown`. |
| Provider echoes Karta's own reply | A verified self-echo returns a terminal `ignored` receipt. Repeating the echo returns that receipt without starting a run. |
| Resource event or untrusted message tries to supply its own reply target | A resource event can finish without a reply job. A permitted conversational reply uses the saved origin, including its thread. |

## Done when

1. The operator has reviewed and accepted the wire profile, authority boundaries, unresolved-outcome rules, and initial loss assumption for input that Karta has not accepted.
2. The Connector Spec v1 records its standards and compatibility rules. The machine-readable profile, schemas, error catalog, and fixtures spell out success and failure responses. Two independent language runtimes can parse the fixtures and verify their expected schema outcomes. Full worker conformance begins in the implementation slices.
3. Every open decision that affects the local worker, ingress, or delivery contracts is resolved or explicitly outside the first profile. Later provider and packaging decisions do not block the synthetic round trip.
4. The companion HTML deck opens offline and its examples and scope match the Connector Spec v1.
5. The first OpenSpec implementation change can cite the ratified profile and produce its production OpenAPI delta before handler work begins.
