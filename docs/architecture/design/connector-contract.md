---
id: docs.architecture.design.connector-contract
title: Karta connector contract v1
type: design
area: architecture
status: active
summary: The connector contract v1: what the runtime promises a connector package — its operations, schemas and examples.
tags: [reference, connector, hooks, providers, chat, session]
updated: 2026-12-19
---
# Karta connector contract v1

**Status** — Draft for contract review. The operations, schemas, and examples below describe proposed behavior. The accepted HTTP interface will be defined in [the daemon OpenAPI contract](../../../contracts/openapi.yaml).

The approved [Connector Spec v1](connector-spec-v1.md) defines the initial local wire profile and its fixtures. This design document explains the broader model and later capabilities. See the [Slice 0 decision](connector-contract-slice-0.md), [HTML deck](../../ux/mockups/concepts/connector-overview.html), and [delivery plan](connector-delivery-plan.md).

## What to borrow

| Ecosystem | Observed design | Decision for Karta |
| --- | --- | --- |
| OpenClaw | Channel plugins normalize provider events and use shared lifecycle helpers for authorization, routing, session recording, and reply dispatch. Outbound adapters handle provider delivery. Durable delivery can reconcile an uncertain send before retrying. [Channel inbound API](https://docs.openclaw.ai/plugins/sdk-channel-inbound) · [Channel outbound API](https://docs.openclaw.ai/plugins/sdk-channel-outbound) · [Retry policy](https://docs.openclaw.ai/concepts/retry) | Keep routing and delivery state in the host. Require an explicit uncertain outcome. Give adapter authors a wire contract so they can use any runtime. |
| Hermes platform plugins and relay | Python platform plugins register with the gateway. Hermes also publishes a separate relay wire contract with capability discovery, normalized event identity, outbound actions, and credential isolation. Its gateway dials the relay over WebSocket. [Platform adapters](https://hermesagent.com/docs/developer-guide/adding-platform-adapters) · [Relay contract](https://hermesagent.com/docs/developer-guide/relay-connector-contract) | Put the provider edge in a separate process and negotiate a small capability set. Use local HTTP requests and durable work claims for the first version. A remote relay can map the same operations later. |
| Hermes hosted connectors | Hosted connectors associate tools with linked app accounts and distinguish these accounts from plain MCP servers. Hermes also treats messaging delivery and agent-callable tools as different permissions. [Hosted tool gateway](https://hermesagent.com/docs/user-guide/features/tool-gateway) · [Platform adapter guidance](https://hermesagent.com/docs/developer-guide/adding-platform-adapters) | Give each connection its own account and grants. An incoming chat can authorize a reply in that conversation without authorizing a new message to a different recipient or access to other app resources. |

## Roles and capabilities

A **connector** is a separate process that exchanges JSON with Karta. The connector owns provider credentials, signature verification or polling cursors, normalization, and provider API calls. Karta owns authorization, routing, admission, durable receipts, and outbound jobs. A connector may implement any combination of the following capabilities.

| Capability | Direction | v1 operation |
| --- | --- | --- |
| Event ingestion | Connector → Karta | Submit a typed event. A `message.received` can trigger a reply. A `resource.changed` can trigger work without a conversation. |
| Reply delivery | Karta → connector | Deliver one final text reply to the stored origin of an accepted message. |
| Agent actions | Karta → connector → Karta | Execute a declared, authorized operation and return its typed result. Examples include `mail.search`, `mail.create_draft`, and `message.send`. Each operation has separate grants. |

The first conformance slice covers text ingestion and reply delivery with a synthetic provider. The action capability is specified here so connector authors can design one process for all three directions. It is optional for the first slices and must be negotiated explicitly. The contract reserves declarative setup metadata for future UI configuration. Rendering that UI, running real OAuth flows, and provisioning provider webhooks are later work. Attachment transfer, editing, typing previews, installation, and broker bindings are also later extensions.

**Initial inbound assumption** — One submission attempt per event is sufficient. If Karta is unavailable or refuses the event before durable acceptance, the connector reports the failure and the event may be lost. Automatic retry and buffering at the connector edge are future work. Karta still owns recovery for events it has durably accepted. Outbound delivery and reconciliation keep their existing scope.

## Identity and authority

- **Connector definition** — A versioned description of provider capabilities and setup requirements. A trusted definition is available before a worker connects or an account is linked.
- **Provider app** — One configured instance of the definition, with app-level settings and credentials. Several connections can use the same provider app. A provider can scope a webhook subscription to the app or to an individual account.
- **Connection** — One linked external account under a provider app. Karta issues an opaque `connection_id` and a revocable credential scoped to that connection. Multiple workers may share a connection and compete for its jobs. Their credentials are scoped to one account's authority.
- **Route** — Operator-owned policy that maps an enabled connection, event type, and source scope to one eligible Karta entry agent and a session policy. The entry agent can lead a team through existing Karta delegation. Credentials, manifests, and inbound payloads cannot add grants. The first profile grants same-conversation replies. Later action grants name the calling agent, connection, and action version.
- **Source** — Provider-observed identity containing `scope_id` when applicable, `conversation_id` for messages, optional `thread_id`, and `sender_id` when the provider supplies it. The connector verifies its provenance at the provider edge. Values are opaque and case-sensitive. A thread without its parent conversation is invalid. Platform account, conversation, thread, and sender each have separate meanings.

Karta derives the connection from the authenticated credential. A request body cannot choose another account, agent, model, ward, session, or reply destination. Karta also treats agent selectors and command-like strings inside provider text as content. The operator can choose a shared conversation session or sender-specific sessions. At minimum the binding distinguishes connection, provider scope, conversation, thread, and route. A sender-specific route also includes authenticated sender identity. Resource events use their scoped resource identity in place of the conversation. A missing required discriminator fails closed. Karta persists the resolved binding with the first accepted event and rechecks current grants before dispatch or egress. A policy change can cancel queued work. It cannot silently reroute old work or revoke a provider side effect already in flight.

The connector runtime API has its own scoped credentials and local transport. It does not inherit authority from `server.api_token`, the operator SSH tunnel, or the general daemon API. A process running with the operator's OS privileges can still reach local resources outside this contract. Support for untrusted executables requires a separate execution and network isolation policy. Provider credentials, raw provider callbacks, and provider response dumps do not travel through the runtime API. Local persistence follows the repository's storage rules. Sending connector data off-device requires an operator-enabled route and a ratified policy for that egress. [Karta security model](../security.md) · [Repository constitution](../../../AGENTS.md)

## Installation and runtime layout

An installed connector is a local executable package. Its source can live in its author's separate repository. Karta uses its published descriptor and the connector protocol. Node, Python, and native executables all run as separate worker processes.

| Proposed path under the active Karta home | Contents |
| --- | --- |
| `~/.zbot/connectors/<connector-id>/<package-version>/` | Installed `connector.json` descriptor, entry point, and package-specific dependencies. A Node worker can keep its local dependencies here. A Python worker can use a virtual environment dedicated to this installed version. |
| `~/.zbot/config/connectors/` | Operator-approved package version and launch record, provider app and account settings, routes and grants, and secret references. Future Settings and CLI clients manage these through the daemon. |
| `~/.zbot/data/connectors/runtime/` | Karta-owned connector receipts, job state, and other operational records. Conversation data stays in the existing session store. |
| `~/.zbot/data/connectors/workers/<app-id>/` | Mutable working data allocated to a configured provider app, including per-account cursors or diagnostic state as needed. Separate linked accounts use their own work state. |
| Approved credential store | Secret values, scoped to their app or connection. |

These paths use the default home for illustration. A custom Karta home uses the same relative layout. Versioned package contents are treated as immutable after installation. An upgrade stages a separate version, validates its descriptor and runtime, and switches the active launch record after operator approval. App settings and linked account IDs are independent of package versions. Changing versions cannot silently reset webhook subscriptions, migrate account settings, or widen existing grants.

`connector.json` identifies the package version, supported connector protocol versions, setup descriptor, runtime requirements, and entry point. The approved launch record resolves an executable, argument list, and working directory. For example, a Node launch can use an approved `node` binary and the installed worker script. A Python launch can use the installed version's virtual environment interpreter and its worker module. Karta runs an explicit argument list. Config values, events, and model text do not become shell commands. The worker gets its scoped Karta identity and the working paths it needs. The same contract can support an operator-managed executable through an explicitly registered local launch record.

Installation, enablement, and account linking are separate operations. Inspect the descriptor before executing package code. Enable only the approved runtime and version. Dependency installation and updates require an explicit operator action, and happen outside the normal daemon startup and agent turn. The first contract fixtures can use explicit launch records while installer UX is still pending. Ratify these local paths in the repository constitution when the install layout is adopted. [Repository constitution](../../../AGENTS.md)

## Disable, disconnect, and uninstall

The operator chooses the scope in the CLI or a future UI. A removal preview identifies the affected worker versions, provider apps, accounts, routes, job counts, owned subscriptions, and local files. It also shows what will be retained and which provider cleanup may be needed. Execute removal through the operator management interface. A worker credential cannot remove its installation or disconnect an account.

| Operation | Effect |
| --- | --- |
| **Disable** | Pause the selected app or connection and stop its new event admissions, dispatches, and job claims. Stop any supervised worker that has no enabled connections left. Keep configuration, credentials, and history. On re-enable, the operator can resume or cancel held work. |
| **Disconnect account** | Remove the selected account's active routing and grants, revoke its Karta runtime credential, and clear its locally stored provider credentials after any authorized cleanup. Cancel its queued work and retain receipts under the normal retention policy. Other accounts on the app continue to operate. |
| **Remove provider app** | Disconnect its accounts, remove its configuration and secret references, and offer to remove any webhook subscription this app owns. A subscription already managed outside Karta requires separate operator action. |
| **Uninstall package version** | Remove only the selected managed package and its dedicated runtime dependencies after all launch records have been switched or detached. Keep account configuration, webhook registrations, and history. For an operator-managed executable, remove only the Karta registration. |
| **Purge connector data** | Separately confirm deletion of selected worker state and retained connector records. Show any unresolved delivery outcomes before deletion. Karta session and ward deletion use their own controls. |

**Stop new work first.** Persist the change before stopping processes so a daemon restart cannot reactivate the connector. Invalidate leases that have not reached `begin`. Allow a bounded drain for already-started operations. During the drain, accept only outcomes for their existing attempts. If an effectful call remains unsettled, record it as `unknown` and keep it available for reconciliation. A removed connector's jobs must not be assigned to another account or restarted after reinstall. Karta can keep an already-admitted agent turn and its history, while blocking new delivery for the removed route. [Outbound job outcomes](#outbound-jobs-and-outcomes)

**Treat provider cleanup as a separate result.** Revoke provider authorization or remove a subscription only when the operator approves and the adapter supports it. Disconnecting one account leaves a shared app subscription active for the other accounts. If the provider is unavailable, finish disabling local access and report `cleanup_pending` or `manual_cleanup_required` with the affected resource. Retain a scoped credential reference for retries only with operator approval. If the operator chooses immediate credential removal, clear it and record the remaining manual cleanup. A provider call that already succeeded is an external effect and has its own lifecycle.

Removal should be repeatable by operation ID. Report local removal and provider cleanup independently so a retry cannot repeat completed destructive work. Reinstalling a package does not restore revoked grants or revive old jobs. Default retention keeps audit receipts and unresolved outcomes. Delete only files that the Karta installer owns for the selected version, and never follow paths into a developer checkout, global runtime, another installed version, or a ward.

## Configuration and setup metadata

The setup descriptor belongs to the trusted connector definition. The operator can inspect it before starting a worker, and a future UI can render it without provider-specific code. The worker's runtime manifest reports capabilities for one authorized connection. It cannot replace the setup descriptor, introduce a credential destination, or create a provider subscription on its own. [Hermes account management](https://hermesagent.com/docs/reference/tools-reference#connections-toolset)

| Descriptor | Required information |
| --- | --- |
| `definition_id`, `setup_version`, `display_name` | Stable definition identity, independently versioned setup schema, and a human-readable name. Incompatible field changes require a new setup version. |
| `config_schema` and `ui_fields` | JSON Schema for ordinary configuration, including required fields, allowed values, safe defaults, and constraints. UI hints identify each field's label, help text, group, order, and scope (`app` or `connection`). Use plain text and declarative controls for strings, numbers, booleans, URLs, enums, and lists. The server validates the schema even if the UI already did. |
| `secret_fields` | Stable keys, labels, scope, required conditions, and source (`operator`, `generated`, or `authorization`). Covers client secrets, API keys, shared verification secrets, and OAuth tokens. Versioned metadata contains no secret values or default secrets. |
| `authentication` | Mode (`none`, `api_key`, `token`, `oauth2`, or `external`). For OAuth, declare authorization flow, app client ID and secret field references, callback type, requested and optional scopes with their purpose, and how the provider account is identified. Credentials and endpoints belong to the trusted definition or adapter. |
| `event_sources` | List of stable source IDs, mode (`webhook`, `poll`, or `external`), subscription scope (`app` or `connection`), supported event types, and required configuration and permissions. For webhooks include callback reachability, registration and verification methods, notification verification or confirmation requirements, and the acknowledgment deadline when the provider has one. |

Setup and runtime use separate authorities. A future operator-only management interface can read the descriptor and redacted setup status, validate or save configuration, accept write-only secret entry, start or reconnect authorization, and verify, enable, or disable an event source. These operations can support a CLI and a Settings screen. The runtime credential grants none of these operations. Secret reads return status such as `configured` or `missing`. Opaque secret references point to an approved store. An implementation needs an explicit storage policy before it accepts provider secrets. Credentials must never appear in config exports, events, job payloads, or logs. Untrusted event data and the agent cannot change setup or request broader access.

For OAuth, bind the callback to the pending setup operation, selected provider app, and intended account connection. Verify state and redirect matching and exchange the code outside the browser UI. Require PKCE for public OAuth clients and use it for confidential clients when the provider supports it. Record the scopes actually granted and gate each capability on those scopes. The account identifier comes from the provider's authorized response. If token refresh returns a replacement, persist it through the credential store without exposing it to the UI. Reconnect or revocation changes the connection's readiness. [OAuth 2.0 security best practice](https://www.rfc-editor.org/rfc/rfc9700.html)

Track account authorization and event-source readiness separately. A linked account can have a webhook waiting for verification, or can work for reads while its event source is disabled. Record the subscription's provider ID and scope so reconnect can reuse it. An account disconnect removes that account's routing and grants. A shared app subscription stays active for other linked accounts. Replacing or deleting a provider app's existing subscription requires explicit operator action.

### Telegram bot profile

Telegram is the first live-provider candidate in Slice 8. The operator provisions a write-only bot token and pins the numeric bot identity returned by `getMe`. Token rotation must verify the same bot before the worker resumes. The bot token stays in the platform keyring and reaches only the trusted worker through an approved launch handoff. Bot identity and polling readiness are separate. [Telegram Bot API getMe](https://core.telegram.org/bots/api#getme)

A single worker polls `getUpdates` for new messages from explicitly allowlisted chats or forum topics. A configured webhook blocks polling and remains operator-owned. The worker maps the bot identity, chat ID, optional topic ID and sender ID to the normalized source. It derives the connection-scoped event ID from Telegram's `update_id` and preserves the original `message_id`. Use decimal strings for provider IDs on the connector wire. Karta selects the configured lead and session from its own route. [Telegram Bot API updates](https://core.telegram.org/bots/api#getting-updates)

Poll offset advances only past updates with a confirmed acceptance or recorded terminal disposition. If a request outcome is uncertain, the worker checks the receipt and pauses before acknowledging that update if it remains unresolved. This retains the initial single-attempt behavior while using Telegram's upstream queue for delivery. Telegram retains pending updates for at most 24 hours, so a paused worker does not provide an offline delivery guarantee. General durable buffering, automatic resubmission, and cursor recovery remain in Slice 12. [Telegram Bot API getUpdates](https://core.telegram.org/bots/api#getupdates)

After a successful job `begin`, the worker makes one plain-text `sendMessage` call using the stored chat, optional topic, and original message as the reply target. Disable fallback when the original message is unavailable. Record the returned Telegram message ID on success. Reject payloads that exceed either Karta's configured limits or Telegram's send limit. If the send might have happened, preserve `unknown` and require evidence before settlement. This profile supplies no automatic resend after an ambiguous outcome. [Telegram Bot API sendMessage](https://core.telegram.org/bots/api#sendmessage) · [ReplyParameters](https://core.telegram.org/bots/api#replyparameters)

The fake Bot API tests the full round trip before live testing is considered. The operator separately approves the test bot, allowed chat, and egress and model data path. Karta's listeners stay on loopback.

### Strava setup example

This is a later provider example.

This excerpt shows the relevant setup metadata. `client_id` is ordinary app configuration. The client secret, webhook verification token, and athlete refresh token occupy separate secret slots. OAuth links an athlete account. Webhook registration is a separate app-level operation with a callback Strava can reach. [Strava OAuth](https://developers.strava.com/docs/authentication/) · [Strava webhook subscriptions](https://developers.strava.com/docs/webhooks/)

```json
{
  "definition_id": "strava",
  "display_name": "Strava",
  "setup_version": 1,
  "config_schema": {
    "type": "object",
    "required": ["client_id"],
    "properties": {
      "client_id": {"type": "integer", "minimum": 1},
      "webhook_callback_url": {"type": "string", "format": "uri"}
    }
  },
  "ui_fields": {
    "client_id": {"scope": "app", "label": "Client ID", "group": "App"},
    "webhook_callback_url": {"scope": "app", "label": "Webhook callback URL", "group": "Events"}
  },
  "secret_fields": {
    "client_secret": {"scope": "app", "source": "operator", "label": "Client secret", "required_for": ["oauth2", "activity_webhook"]},
    "webhook_verify_token": {"scope": "app", "source": "generated", "label": "Webhook verification token", "required_for": ["activity_webhook"]},
    "refresh_token": {"scope": "connection", "source": "authorization", "label": "OAuth refresh token"}
  },
  "authentication": {
    "mode": "oauth2",
    "flow": "authorization_code",
    "client_id_field": "client_id",
    "client_secret_field": "client_secret",
    "callback_kind": "oauth_redirect",
    "scope_requirements": [{"id": "activity:read", "purpose": "Receive events for visible activities"}],
    "provider_account_key": "athlete.id"
  },
  "event_sources": [{
    "id": "activity_webhook",
    "mode": "webhook",
    "subscription_scope": "app",
    "max_subscriptions_per_scope": 1,
    "event_types": ["resource.changed"],
    "requires_scopes": ["activity:read"],
    "required_fields": ["webhook_callback_url"],
    "registration": "adapter_managed",
    "callback_reachability": "provider_reachable",
    "registration_verification": {"method": "challenge", "secret_field": "webhook_verify_token"},
    "notification_assurance": "confirm_with_provider",
    "ack_deadline_ms": 2000,
    "account_routing": {"event_field": "owner_id", "source": "linked_provider_account"}
  }]
}
```

In a future UI, the operator configures the Strava app, selects **Connect account** for authorization, then enables the app's webhook source. The OAuth redirect and webhook callback serve different purposes and must be tracked separately. Strava permits one subscription per application. When an activity notification arrives, the adapter uses `owner_id` to find the connection already linked to that athlete, and imports an authorized `resource.changed` event. The activity ID identifies a resource and can recur across distinct events. The adapter must document how it derives stable event IDs for duplicate notifications. A notification cannot create or relink an athlete account. The registration challenge proves control of the callback URL. If notifications do not carry independently verifiable authentication, treat them as hints and confirm eligible activity data through the linked account before acting on it. [Strava webhook events](https://developers.strava.com/docs/webhooks/)

The webhook receiver is the connector edge or an operator-approved relay. The general Karta API remains local. Strava requires an acknowledgment within two seconds and may repeat delivery if it receives none. Those provider retries differ from the connector-to-Karta retry policy. The initial iteration still assumes one submission attempt. The later buffering path covers deployments that need to acknowledge quickly and preserve the event through Karta downtime. [Strava webhook acknowledgments](https://developers.strava.com/docs/webhooks/)

## Proposed HTTP binding

Version 1 uses JSON over a local, connector-scoped HTTP surface. The proposed base path is `/api/connectors/v1`. Paths below are relative to that base. The same semantics must be usable without SSE. A future SSE feed can hint that work is ready. A later relay, WebSocket, or broker binding must preserve the same IDs, authorization, and recovery rules.

| Method and path | Request and response |
| --- | --- |
| `GET /self` | Return the authenticated `connection_id`, supported protocol version, effective capabilities and limits, and the enabled action versions. A worker can call this after restart or credential rotation. |
| `PUT /manifest` | Publish `protocol_version: 1`, `event_types`, `job_kinds`, `limits`, and optional `actions` for this connection. Return the subset enabled by operator policy. Identical manifests are repeatable. Replacing a manifest does not grant access or change the schema version of a queued invocation. |
| `PUT /events/{event_id}` | Submit one normalized event. `202` means durable acceptance for dispatch. `200` returns either a durable `ignored` receipt for a verified self-echo or the existing receipt for the same input. |
| `GET /events/{event_id}` | Return the current receipt for this connection, including terminal state when available. |
| `POST /jobs/claim` | Request includes `claim_id` and `mode` (`execute` or `reconcile`). Return one eligible job with a fresh lease or `204` if none is available. Retrying the ID after a successful claim returns the same lease while it is valid and `claim_expired` afterward. Use a fresh ID for a new poll. |
| `POST /jobs/{job_id}/begin` | Acknowledge that the matching lease may start the provider call. Idempotent for that lease. The worker must receive confirmation before making an effectful provider call. |
| `PUT /jobs/{job_id}/result` | Commit the outcome with the matching lease and attempt. Repeat reports with the same payload return the original acknowledgment. A stale lease cannot overwrite a newer outcome. |
| `PUT /jobs/{job_id}/reconciliation` | With a reconciliation lease, report `confirmed_succeeded`, `confirmed_unsent`, or `inconclusive` with provider evidence. The worker can look up an existing outcome under this lease. Only a separately granted execution lease authorizes a send. |
| `GET /jobs/{job_id}` | Return the authorized job's current disposition. Use it to check an uncertain result acknowledgment. |

All application errors carry a stable machine-readable `code` and safe human-readable detail. [Connector Spec v1](connector-spec-v1.md#errors-limits-and-conformance) uses RFC 9457 Problem Details and defines exact statuses and codes. Return `not_found` for resource lookups across connections. Temporary responses may include `Retry-After`. A lost response leaves the commit uncertain. Use the original identity when checking the receipt or repeating a request. In the initial iteration, `429` and `503` on inbound submission are reported without automatic resubmission.

## Inbound event and receipt

`event_id` must be stable and unique within the connection for each logical event. A repeated provider message and a later edit are distinct events if edits are supported. Karta compares typed, normalized fields independent of JSON key order. Transport metadata and retrieval timestamps do not affect equality. Keep the existing-receipt response as a safeguard against incidental duplicates and as the basis for later retries. A connector that controls provider acknowledgment or cursor advancement should wait for durable acceptance. Providers that require an earlier acknowledgment and guaranteed delivery need the future buffering path.

Example body for `PUT /events/update-4182`.

```json
{
  "type": "message.received",
  "source": {
    "scope_id": "workspace-7",
    "conversation_id": "room-12",
    "thread_id": "topic-8",
    "sender_id": "person-42"
  },
  "data": {
    "message_id": "message-4182",
    "text": "Please summarize the open items."
  }
}
```

For `message.received`, `source.conversation_id`, `data.message_id`, and nonblank `data.text` are required. `scope_id` and `sender_id` are required when routing or provider identity depends on them. `resource.changed` instead requires `source.scope_id` when the provider namespaces resources and `data.resource` with opaque `kind` and `id`; `data.change` is one of `created`, `updated`, or `deleted`. Optional event context must match a versioned schema approved for the connection. Karta treats message text and event context as untrusted input.

A receipt exposes `event_id`, `status`, and optional `run_id`, reply `job_id`, or `error`. Suggested states are `queued`, `running`, `completed`, `failed`, `interrupted`, and `ignored`. The state of the agent turn and the delivery state are separately inspectable. An event with no permitted route is refused before admission. An authenticated provider echo can be recorded as `ignored` so repeated echoes settle without creating a run.

Karta commits the event and dispatch obligation before acknowledging it. The dispatcher persists a stable association with an existing Karta goal submission. A crash after admission reuses that association and recovers its disposition. It can pick up work that had not yet started. It does not automatically start an interrupted, previously admitted run again. For one routed session, Karta processes admitted events serially in local acceptance order; a temporarily busy session keeps its pending event. There is no global order across sessions or guarantee of original provider order. [Existing keyed goal submission](../../../contracts/openapi.yaml)

### Future iteration for inbound retries

1. Trigger this work when a provider requires replay, or when connector downtime or Karta backpressure causes unacceptable event loss.
2. Add an optional durable connector buffer with cursor or webhook acknowledgment tied to either a committed Karta receipt or a committed buffer entry. On reconnect, use `GET /events/{event_id}` to resolve a lost acknowledgment. If no receipt exists, resubmit the same ID and normalized input.
3. Retry transient failures with bounded backoff and `Retry-After`. Stop on validation or authorization errors and report events that exceed their retry budget. Set the retry horizon inside Karta's published dedupe window so old events cannot accidentally start new runs.
4. Add conformance cases for Karta downtime, a lost acceptance response, connector restart with buffered events, and exhausted retries. Each case distinguishes delivery to Karta from recovery of work Karta already accepted.

## Outbound jobs and outcomes

Karta creates a durable job when a routed goal produces a final reply permitted by the saved origin, or when an authorized agent calls an enabled action. Worker crashes or receipt replay must not create duplicate jobs. A reply uses a unique `(event_id, reply_slot)` within the connection. An action uses the originating authorized tool call identity. The job has a stable `job_id` and `idempotency_key`, a `kind` of `reply` or `action`, an operation payload, and a worker lease containing `attempt`, `lease_token`, and `lease_expires_at`. Persist the job before advertising it. Recheck grants before a worker begins a provider call.

Example reply job returned from a claim.

```json
{
  "job_id": "job-321",
  "kind": "reply",
  "idempotency_key": "job-321",
  "origin_event_id": "update-4182",
  "payload": {
    "target": {
      "scope_id": "workspace-7",
      "conversation_id": "room-12",
      "thread_id": "topic-8",
      "reply_to_message_id": "message-4182"
    },
    "text": "Two items are still open."
  },
  "lease": {
    "attempt": 1,
    "mode": "execute",
    "lease_token": "opaque-lease-token",
    "lease_expires_at": "2026-12-16T21:01:00Z"
  }
}
```

A negotiated action carries an `invocation_id` and an action payload with the pinned operation name and version, the authorized resource scope, the typed input object, and an absolute deadline. The operator registers the input and result schemas before worker negotiation. The run bridge supplies the caller and execution identity. Karta checks the calling agent and root's grants before admission and again before provider authorization or result disclosure. The first profile can execute simulated reads. A read whose result is lost settles as `result_unavailable` without re-execution. A denied write creates no job. [Scoped action registration](../../development/connector-workers.md#run-a-scoped-connector-action)

The reply target comes from the original accepted event. Model-produced text cannot pick another target. A v1 text reply is one provider message within the advertised limit. Unsupported threading or an oversized reply returns a typed failure. A worker must not redirect, silently truncate, or claim success for a partial delivery. Provider splitting requires a later contract for per-part receipts.

| Situation | Required disposition |
| --- | --- |
| Lease expires before `begin` | Job can return to the queue. The worker had no authority to call the provider. |
| `begin` commits, then the worker stops reporting | Mark the effectful job `unknown`. Do not grant a fresh send merely because a lease expired. |
| Provider confirms success | Report `succeeded` and the provider receipt ID when available. If a completion response from Karta is lost, resend the outcome or read the job. A duplicate report never calls the provider. |
| Provider definitively rejects before an effect | Report `retryable` with a bounded retry hint if recovery is plausible. Report `failed` for permanent errors. Karta applies its retry budget and records the final reason. |
| Provider times out after a request may have reached it | Report `unknown`. Reconcile by provider receipt lookup, by an idempotency key whose guarantees cover the retry, or by explicit operator resolution. Absence from an eventually consistent lookup is not proof that an effect never happened. |

A result report includes `lease_token`, `attempt`, and `outcome`. Success can include `provider_receipt_id` and a typed action `result`; failures carry a stable code and a bounded description. An expired or replaced lease cannot authorize another provider call. A confirmed success settles the job. A confirmed unsent result may requeue it once the original attempt can no longer send. A provider-supported idempotent retry may also be authorized under a new execution lease with the same key. An inconclusive result keeps the job `unknown`. When the provider gives no way to determine the outcome, keep the job visible for operator resolution. The contract guarantees one internal job per logical request. Exactly-once external effects depend on the provider's idempotency or reconciliation guarantees.

Example body for `PUT /jobs/job-321/result`.

```json
{
  "lease_token": "opaque-lease-token",
  "attempt": 1,
  "outcome": "succeeded",
  "provider_receipt_id": "message-4183"
}
```

Karta publishes per-connection limits, lease duration, retry windows, and dedupe retention through `/self`. Retain identities while outstanding, and retain settled identities for the published dedupe window. Keep unresolved unknown jobs available for reconciliation. After that window a connector must not automatically replay a settled identity. Saturation returns backpressure before acceptance. SSE may wake a worker, but a worker that misses every notification can still recover by claiming pending jobs.

## Declared agent actions

Each action descriptor declares `action_id`, `schema_version`, `input_schema`, `result_schema`, and an operator-reviewed `effect` of `read` or `write`. The schemas are JSON Schema documents, and one `(action_id, schema_version)` identifies an immutable shape within a connection. The operator grants a specific action/version on a connection to an eligible agent. An action job uses the same job and lease envelope as a reply. Its `payload` carries `action_id`, `schema_version`, `input`, and `deadline_at`. A successful action report carries a `result` that conforms to the declared schema. Karta validates tool input and result and applies the same auditing and permissions as for other tool calls. The worker cannot choose a different account or rewrite the invocation. Any permitted provider destination in the arguments is checked against the grant where applicable.

Example action job payload for a registered mail search.

```json
{
  "action_id": "mail.search",
  "schema_version": "1",
  "input": {"query": "open items", "limit": 5},
  "deadline_at": "2026-12-16T21:01:00Z"
}
```

For example, a mail connection could allow `mail.search` and `mail.create_draft` while leaving `mail.send` disabled. An action timeout does not authorize another write. If an action is already in flight, it follows the same unknown-outcome and reconciliation rules as replies. MCP may expose an approved tool facade when it helps discovery. It is independent of event admission and the delivery ledger.

## Conformance and decisions before freezing the schema

| Scenario | Expected outcome |
| --- | --- |
| An identical inbound event arrives twice | Same event receipt, one Karta run, at most one reply job. Changed payload under the same ID conflicts. This tests duplicate handling without an automatic retry loop. |
| Two accounts or two topics share the same external identifier | Separate routing, sessions, and receipts. A worker cannot read or claim another connection's work. |
| A worker dies before `begin` | The job is reclaimable. A stale lease cannot begin or finish the new attempt. |
| A worker dies after the provider sent the reply | The job becomes `unknown`. Reconciliation can settle it without sending again. |
| The process restarts between run success and job creation | Recovery creates the same reply obligation once and preserves the original destination. |
| An event asks the agent to send to another conversation | The originating reply destination is preserved. A separate send action needs an explicit grant. |
| A manifest declares a new write action | The worker can advertise it. No model can use it until the operator grants it. |
| A Node worker and a Python worker use the same protocol | Each launches with its approved executable and isolated dependencies. Switching package versions preserves account IDs and operator grants. |
| An operator removes a package version used by an enabled app | Preview identifies the launch records. Removal waits for a switch or explicit detach. An operator-managed checkout stays intact. |
| A connector is removed after starting an external send | New claims and sends are blocked. An unsettled attempt remains `unknown`, and reinstall does not replay it. |
| Provider cleanup fails during account disconnect | Local credentials and grants are disabled. The remaining provider-side cleanup stays visible and can be retried only under operator authorization. |
| The UI or CLI reads a definition before any account is linked | It can determine required fields and setup steps. A credential read returns status with no secret value. |
| OAuth succeeds but the webhook callback is unreachable | Account authorization is ready. The event source reports the callback problem and remains inactive. |
| Two Strava athlete connections share the same app | They share one webhook subscription and route by the linked athlete ID. Disconnecting one account leaves the other account's source usable. |

Begin with two independent subprocess fixtures for the same HTTP contract, one for a message provider and one for a resource event source. The messaging fixture submits an event once and demonstrates a worker crash after the external effect and subsequent reconciliation. Exercise duplicate admission in a separate contract test. The resource-event fixture must demonstrate that a trigger can run without a reply address. Add an action fixture with a permitted read and a denied write before claiming action conformance.

Before freezing OpenAPI, decide the default dedupe and retention windows, job lease and retry limits, and the operator procedure for resolving unknown deliveries. Validate routing fixtures for two accounts and two threads whose IDs overlap. Resolve the local policy for connector credentials and external egress before shipping any live provider. The setup descriptor is shared by future UI and CLI clients. The runtime contract needs neither a specific Settings layout nor a connector marketplace or broker deployment.
