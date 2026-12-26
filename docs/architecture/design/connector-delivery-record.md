---
id: docs.architecture.design.connector-delivery-record
title: Connector implementation delivery record
type: design
area: architecture
status: active
summary: The record of the connector implementation as delivered — the language-independent synthetic-provider framework and the managed local worker profile.
tags: [reference, connector, wards, providers, contract, frontend]
updated: 2026-12-19
---
# Connector implementation delivery record

**Archived 2026-12-18.** The delivered milestone covers a language-independent synthetic-provider framework and the trusted local managed read-action profile. Karta's OpenAPI contract remains authoritative for the HTTP and worker interfaces.

## Completed changes

| Work | Archived change |
| --- | --- |
| SSH access guidance, bidirectional stdio and recoverable goal admission | [Programmatic agent access](../../../openspec/changes/archive/2026-12-18-add-programmatic-agent-access/proposal.md) |
| Trusted registration, worker credentials and capability negotiation | [Local worker registration](../../../openspec/changes/archive/2026-12-18-register-local-connector-worker/proposal.md) |
| Durable inbound event acceptance and lead-agent dispatch | [Event ingress](../../../openspec/changes/archive/2026-12-18-accept-and-dispatch-connector-events/proposal.md) |
| Fenced replies and uncertain-outcome recovery | [Reply delivery](../../../openspec/changes/archive/2026-12-18-deliver-and-recover-connector-replies/proposal.md) |
| Scoped disable, disconnect, removal, drain and purge | [Connector lifecycle](../../../openspec/changes/archive/2026-12-18-manage-connector-removal/proposal.md) |
| Configuration, keyring secrets and synthetic OAuth | [Account setup](../../../openspec/changes/archive/2026-12-18-configure-and-link-connector-accounts/proposal.md) |
| Inbound and outbound Telegram round trip against a simulator | [Telegram bot connector](../../../openspec/changes/archive/2026-12-18-add-telegram-bot-connector/proposal.md) |
| Scoped versioned agent actions and reliable typed results | [Scoped actions](../../../openspec/changes/archive/2026-12-18-add-scoped-connector-actions/proposal.md) |
| Connector operator settings and previews | [Connector settings](../../../openspec/changes/archive/2026-12-18-render-connector-settings/proposal.md) |
| Git and ZIP package review, install and managed activation | [Package import](../../../openspec/changes/archive/2026-12-18-add-connectors-from-git/proposal.md) |
| UX metadata, startup recovery, association, versions, direct agent invocation and compact connector list | [Final UX and resume](../../../openspec/changes/archive/2026-12-18-complete-connector-ux-and-resume/proposal.md) |

The archived changes retain their original decisions and recorded task completion. Main OpenSpec requirements under `openspec/specs` are synchronized with the delivered follow-up behavior.

## Current operator experience

The main **Connectors** destination supports HTTPS Git and local ZIP review. Installation shows the pinned package and declared capabilities. Eligible packages default to activation with a visible agent/scope selection and automatic startup on Linux when supported. A single-connection installed app appears as one row with its icon, name and effective status. Manage, App settings and Usage guide use shared tab styles. Multiple accounts remain individually selectable.

The local operator can inspect readiness, configure descriptor fields, save write-only secrets, register disabled accounts, edit reviewed routes and action grants, preview scoped lifecycle operations, and review compatible package updates, rollback and inactive-version removal. Mobile browsers receive redacted status. A pending mobile approval appears in the host connector workspace with the matching code and explicit approval or decline. There is no permanent mobile access header button.

## Agent and worker behavior

Assigned agents can discover currently ready operations with `karta connector list` and invoke them directly using `karta connector call --json …` or through the Bash bridge. Agent and root grants, worker manifest negotiation, scope, policy and lifecycle fences bind each invocation.

An automatically approved Linux managed connection retains desired enabled intent across Karta shutdown while the old generation and credentials are revoked. Startup verifies the package, runtime, stable agent/ward identities and lifecycle policies, obtains exclusive launch ownership, and negotiates a new generation. Explicit Disable persists. Unexpected failure triggers bounded recovery. Unsupported automatic recovery platforms retain manual activation where the managed supervisor is supported.

## Verification record

- Real product conformance exercised Echo before restart, after normal restart and after abrupt process termination. Explicit Disable persisted through a further restart.
- The user confirmed Echo invocation. The live installed Echo also returned Ready after rebuilding and restarting Karta with its saved automatic approval.
- The latest connector UI suite passed all 13 browser cases. Native WebKit connector tests, connector race tests, CLI conformance, daemon and product API conformance, architecture, lint and hygiene passed during the implementation.
- The combined `task verify` invocation encountered the host's Linux inotify instance limit. The affected boot and catalog tests passed individually, and subsequent verification gates passed separately. The combined command did not pass in one invocation.
- Darwin arm64 connector worker tests cross-compiled. Linux is the runtime-qualified automatic startup profile.

## Outstanding scope

The Telegram simulator milestone is archived with its **live test approval task unchecked**. A real test bot and allowlisted chat, approved data and egress paths, credential handoff and uncertain-delivery procedures are still required before live testing. No live provider authorization is inferred from this delivery.

General live OAuth and provider-backed managed workers, webhook subscriptions, external-effect actions, automatic dependency installation, generalized inbound retry/buffering (slice 12), remote and broker transport bindings (slice 13), agent-centric and standalone workspace plugins, and ACP protocol implementation remain future work.

## References

- [Connector Spec v1](connector-spec-v1.md), [contract rationale](connector-contract.md), [delivery plan](connector-delivery-plan.md) and [companion deck](../../ux/mockups/concepts/connector-overview.html).
- [Connector UX Spec v1](connector-ux-spec-v1.md) and [automatic resume policy](connector-resume-policy.md).
- [Authoring and operator guide](../../development/connector-workers.md), [CLI guide](../../development/cli.md) and [product context](../../product/product.md).
