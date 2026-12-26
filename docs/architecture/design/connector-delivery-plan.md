---
id: docs.architecture.design.connector-delivery-plan
title: Connector delivery plan and edge cases
type: design
area: architecture
status: active
summary: The connector delivery plan: the slices, their order, and the edge cases each must cover.
tags: [reference, connector, providers, session, contract, frontend]
updated: 2026-12-19
---
# Connector delivery plan and edge cases

**Status** — Slices 0–11 are implemented for the synthetic-provider and trusted local read-action milestones. Slice 8 is verified against the Telegram simulator. The live bot trial remains awaiting explicit approval. Slice 11 includes compatible managed package replacement, rollback and inactive-copy removal. The [Connector Spec v1](connector-spec-v1.md), [Connector UX Spec v1](connector-ux-spec-v1.md), [automatic resume policy](connector-resume-policy.md) and [HTML deck](../../ux/mockups/concepts/connector-overview.html) describe the delivered contracts. Slices 12 and 13 remain future work.

## Rules that apply across slices

- **Inbound submission is single-attempt initially.** Before Karta durably accepts an event, the connector reports a failed submission and the event may be lost. An incidental duplicate with the same identity gets the original receipt. A lost acknowledgment can be investigated by reading the receipt. Automatic connector-side retry, buffering, and cursor recovery are a later capability.
- **Acceptance transfers responsibility.** After durable acceptance, Karta owns the dispatch obligation. Recover queued work that has never started. Recover the disposition of admitted work through the existing keyed goal receipt. An interrupted run with possible side effects requires an explicit new attempt. [Existing daemon contract](../../../contracts/openapi.yaml)
- **Sender, destination, and authority come from different sources.** The worker attests to provider-observed identity, Karta determines the account from the credential and the route from operator policy, and the original accepted event determines a reply's destination. Provider content has no control-plane authority.
- **An effectful send may have happened.** A lease grants at most one attempt to call a provider. Before `begin`, Karta can reclaim the job. After `begin`, loss of evidence becomes `unknown`. A timeout, expired lease, or empty eventually consistent lookup alone cannot authorize a resend.
- **Local-first is a release boundary.** Local fixtures exercise the first slices. Live provider data, persistent remote state, public callback topology, and connector secret storage require explicit decisions under the repository constitution. Use trusted executables with scoped credentials. An untrusted-plugin sandbox is a separate change. [Karta security model](../security.md) · [Repository constitution](../../../AGENTS.md)

## Sequence and exit tests

| Slice | Depends on | Scope | Exit test |
| --- | --- | --- | --- |
| **0. Deliver the Connector Spec and companion deck** | — | Agree the standards profile, wire identities, authority, states, errors, setup and manifest versions, operating limits, and local trust boundary. Create machine-readable schemas and canonical fixtures. [Slice 0 review spec](connector-contract-slice-0.md) | The versioned spec and HTML deck agree. Two language runtimes validate the fixture expectations. Each allowed and forbidden transition has an expected response. Limits and provider-release decisions are recorded explicitly. |
| **1. Register a trusted local worker** | 0 | Load a definition before execution. Register an operator-approved executable, app, connection, credential, and route. Add manifest negotiation, disable and credential revocation, and safe status output. Use explicit launch records. | A Node worker and a Python worker can identify themselves under separately scoped connections. A forged account, incompatible protocol, unapproved capability, and revoked credential are refused. The general daemon API remains outside the worker surface. |
| **2. Accept and route inbound events** | 1 | Validate `message.received` and `resource.changed`, resolve a single permitted route, persist the immutable origin and dispatch obligation, and expose receipt lookup. Bound pending work per account and session. | An accepted event survives a process kill. Two accounts and two threads with the same external IDs stay isolated. An incidental duplicate creates one obligation. Store failure and saturation never return accepted. |
| **3. Dispatch accepted events to Karta runs** | 2 | Assign the target session and deterministic goal submission key once. Use the existing admission path and recover using its durable receipt. Serialize work per routed session and keep resource events independent of chat destinations. | Kill Karta before dispatch and after goal admission but before recording its result. The same event still has at most one admitted run. A busy session drains in local acceptance order. A resource event can finish without a reply destination. |
| **4. Deliver final replies using worker jobs** | 3 | Create one durable job for a permitted final reply. Implement claim, begin, result, and lookup with lease fencing. First exercise the happy path against a fake provider. | The worker sends one message to the original thread, reports the provider receipt, and repeats its result report safely if Karta's response is lost. A reply with no permitted destination creates no send. |
| **5. Recover outbound work** | 4 | Exercise process loss at each persistence and network boundary. Implement unknown-state reconciliation, retry budgets, and operator visibility for unsettled jobs. | Crash the worker after the fake provider commits the send. Restart the worker and Karta. The job settles from evidence, with one external effect. A provider without sufficient evidence leaves the job `unknown`. This closes the first complete synthetic round trip. |
| **6. Complete disable, disconnect, removal, and purge** | 1, 5 | Add removal preview, bounded drain, scoped revocation, resumable cleanup, retention, and clear separation of Karta-managed and operator-managed files. Test provider cleanup against fakes. | Remove one account while a sibling shares the app and an effectful job is in flight. The sibling keeps working. The old lease cannot start new work. The uncertain outcome remains visible, and local removal succeeds when remote cleanup is unavailable. |
| **7. Configure apps and link accounts** | 1, 6 | Build operator-facing management operations for app settings, secret references, account linking, scope grants, refresh, reconnect, and revocation. Test an OAuth loop against a fake provider before a real registration. | CLI and UI clients can consume the same descriptor. Partial consent disables only dependent capabilities. An expired or wrong-account callback cannot link an account. Secrets never appear in status or diagnostic output. |
| **8. Prove the Telegram bot round trip** | 2, 3, 5, 6, 7 | Verify bot identity and token provisioning. Long-poll allowed Telegram text into `message.received`, dispatch the configured lead, and deliver its final text as a reply via `sendMessage`. | A fake Bot API proves inbound routing, exactly one accepted run per update, and one fenced reply to the original chat, topic, and message. Uncertain sends remain `unknown`. A live test bot requires explicit approval. [Telegram profile](connector-contract.md#telegram-bot-profile) · [OpenSpec change](../../../openspec/changes/archive/2026-12-18-add-telegram-bot-connector/proposal.md) |
| **9. Add scoped agent actions** | 5, 6, 7 | Register versioned action schemas and per-agent grants. Reuse the job protocol for results, deadlines, and uncertain writes. Start with a permitted read and a denied write. | An agent can run a granted action for the chosen account. A denied destination, stale grant, invalid result, or expired action never triggers an additional provider write. [OpenSpec change](../../../openspec/changes/archive/2026-12-18-add-scoped-connector-actions/proposal.md) |
| **10. Render setup and lifecycle** | 6, 7 | Render descriptor-driven forms, redacted state, consent, routing grants, reconnect, and removal preview using the same management operations as the CLI. Add provider-specific source status as the corresponding provider profiles land. | An operator can tell whether the worker, account, and event source are each ready. Closing the UI during setup or removal permits recovery from the recorded operation. A stale preview cannot delete a newly added account. [OpenSpec change](../../../openspec/changes/archive/2026-12-18-render-connector-settings/proposal.md) |
| **11. Manage installed package versions** | 1, 6 | Start with **Connectors → Add connector** from an HTTPS Git URL or a local ZIP. Review and pin the exact commit or ZIP digest, then register setup in the main sidebar. The install confirmation defaults to explicit activation for eligible packages. Managed activation starts a trusted local Unix read-action worker and grants its declared reads to one selected agent and scope. Compatible replacement, rollback and removal of inactive anchored versions are implemented. Dependency installation and provider handoff remain future work. [Git import change](../../../openspec/changes/archive/2026-12-18-add-connectors-from-git/proposal.md) | An invalid activation leaves the last approved version usable. Upgrading or rolling back preserves account identities, grants, and provider subscriptions. Removing a registered developer worker leaves its checkout intact. |
| **12. Add reliable inbound delivery when needed** | 2, 3, 6 | Add a durable connector buffer, cursor or webhook acknowledgment checkpoints, receipt checks, capped backoff, and terminal failure reporting. Keep the same normalized event IDs. | Karta can be offline while the connector retains input. Restore Karta, replay within the dedupe window, and recover exactly one admitted run per event. Exhausted or expired entries remain visible. [Future retry rules](connector-contract.md#future-iteration-for-inbound-retries) |
| **13. Add remote or broker transport bindings when needed** | 5, 6, 12 | Define a relay, WebSocket, or broker binding only for a concrete distribution need. Preserve authentication, job fencing, acknowledgment meaning, and offline recovery. | Run the same conformance suite over the new transport. Broker acknowledgments cannot substitute for Karta admission or provider completion. A transport outage preserves the same account and delivery boundaries. |

Slices 9–11 are delivered within their stated profiles. Slice 12 may proceed when a provider requires durable inbound retry. The first live provider must pass the relevant cleanup and account-link tests. A deployment that needs to acknowledge upstream immediately **and** retain events while Karta is offline also requires slice 12 before it can go live. Provider-controlled redelivery alone does not change the initial connector-to-Karta policy.

The [Telegram simulator worker](../../development/connector-workers.md#run-the-telegram-bot-api-simulator) exercises the Slice 8 profile over the existing connector API. The live pilot is gated on credential handoff, egress approval, and handling unknown deliveries.

The contract review and synthetic connector conformance checkpoints are complete. A controlled Telegram bot trial still depends on approval of the provider-specific data path. Connector setup, managed installation, scoped actions and the Linux managed-worker resume profile are implemented.

## Edge cases and expected behavior

The slices above own the following conformance cases. Each provider adapter also needs fixtures for its own ID format, access rules, retries, rate limits, and delivery-source behavior.

### Registration, account identity, and setup

| Slice | Case | Expected behavior |
| --- | --- | --- |
| 0–1 | Protocol or setup schema is unsupported | Reject activation before starting the worker. Identify the incompatible version and keep current registrations usable. |
| 1 | Worker claims another app, account, or role | Use the authenticated connection as authority. Deny forged identities and prevent lookup or claim of sibling resources. |
| 1 | One process serves multiple accounts, or two workers serve one account | Each account operation uses its own credential and grants. Workers for the same account compete for a single job lease. |
| 1 | Manifest is repeated, incompatible, or advertises a new write | An identical manifest is repeatable. Incompatible actions require new schema versions. Advertisement cannot grant access. |
| 1, 6 | Disable or revocation races with a new admission or claim | The durable state transition sets the cutoff for admissions and new `begin` authorizations on that generation. An attempt authorized before the cutoff can still reach the provider and may report its result during the bounded drain. |
| 7, 10 | Two operators edit the same settings or rotate credentials together | A revision check refuses a stale save. Changes to an app cannot silently overwrite a newer account binding or grant. |
| 7 | Required config is absent, a secret is unchanged, or a field has the wrong type | Validate before saving. Distinguish keep, replace, and clear for secrets. Report field-level errors with no value disclosure. |
| 7 | OAuth is denied, expires, is replayed, or returns with wrong state or account | Set the setup outcome on the intended pending operation. Reject the callback without changing an existing authorized link. A valid callback can be consumed once. |
| 7 | User grants only some scopes | Record actual scopes. Status explains which sources and actions remain disabled. Broader consent is a separate operator action. |
| 7 | Two refreshes race, or provider rotates the refresh token | Serialize or fence writes so an older credential never replaces the freshest committed token. A refresh failure requiring consent marks the connection as needing reauthorization. |
| 7 | Worker or setup crashes after authorization but before credentials and account identity are committed | Recover an existing committed account or require a fresh authorization. A partial record never becomes enabled. |
| 7 | A descriptor update or OAuth response tries to change the destination for credentials | Use the approved definition and the pending operation's provider identity. Require an operator-approved update for any credential destination change. Provider data never selects a token exchange endpoint. |
| 7 | Same provider account is linked twice, or reconnect returns another account | Use the existing binding for an approved same-account reconnect. Another provider account gets its own identity after explicit linking. |
| 7, 10 | UI closes mid-consent, a consent window is reopened, or credentials are queried | Reattach to persisted operation status. A previous callback cannot authorize a new attempt. Reads return status and redacted labels only. |

### Inbound events, routing, and Karta runs

| Slice | Case | Expected behavior |
| --- | --- | --- |
| 2 | Invalid or unknown type, malformed input, oversized content, or forbidden payload fields | Reject before acceptance with a typed error. A rejected event cannot create a session, run, or reply obligation. |
| 2 | Missing scope, parent conversation, thread, or sender identity required by the route | Refuse the event. No fallback route invents or broadens identity. |
| 2 | Two routes appear to match | Use only a documented priority rule. Reject an ambiguous match instead of launching multiple runs. |
| 2 | Events from separate accounts, rooms, topics, or sender-specific routes reuse provider IDs | Each resolves within its own configured scope. If a provider's raw event ID is unique only within a room or topic, the adapter includes that scope in the normalized event ID. The resulting ID must be unique within the connection. |
| 2 | Same event ID arrives concurrently with the same or different payload | One durable acceptance. Identical input gets the existing receipt. Changed input returns `idempotency_conflict` without overwriting the original event. |
| 2 | Same object is updated twice, input arrives out of order, or provider time is wrong | Dedupe by stable event identity, not by object ID or timestamp alone. Use Karta's acceptance ordering within each session. Preserve the provider time as event data when supplied. |
| 2 | Provider IDs exceed a JavaScript safe integer or contain significant leading zeros | Preserve the provider's exact identifier as an opaque string. Use cross-language fixtures to detect truncation, numeric coercion, and unwanted case folding. |
| 2 | Provider echoes Karta's reply or sends its own bot messages | Suppress verified self-echo by provider identity when available. Unapproved bot traffic cannot establish a reply loop. |
| 2–3 | Provider text contains `$agent`, slash commands, an alternate destination, or policy-changing instructions | Treat text as untrusted content for the fixed route. Karta control-plane commands require their own authorized path. |
| 2 | Store full, unavailable, or dropped mid-write | Return backpressure or unavailability unless admission was already committed. A missing response is ambiguous; receipt lookup determines whether Karta took ownership. The connector reports failure without automatic resubmission in the initial slice. |
| 3 | Session is busy, deleted, or reassigned between acceptance and dispatch | Queue while the original authorized route is busy. If the binding is gone or policy changes, hold or cancel as specified rather than silently moving the event. |
| 3 | Existing goal intake interprets content as agent or session selection | Use an internal admission path that enforces the already-resolved route. Test with actual Karta command-like input before claiming conformance. |
| 3 | Crash before goal dispatch, after goal admission, or after run termination | Resume only never-admitted work. Reconcile an existing goal receipt under the same key. Never start an admitted interrupted run again automatically. |
| 3 | Concurrent workers drain the same acceptance or a later run reuses the session | A single admission owns the event. The connector receipt and any derived reply stay tied to the original run's immutable identity. |
| 3–4 | Resource event has no reply address, or goal fails, is cancelled, or has no eligible final text | Record the terminal disposition. A failed or cancelled run and tool-progress text do not create a normal reply job. Resource events require a separately approved delivery action to produce egress. |

### Outbound jobs, actions, and uncertainty

| Slice | Case | Expected behavior |
| --- | --- | --- |
| 4 | Process dies between run success and creating the reply job | Recovery uses the same event and reply slot to create one durable job with the saved destination. |
| 4 | Worker retries a lost claim response or two workers claim simultaneously | The retained claim ID returns the originally assigned lease while it is valid. An expired claim ID does not allocate a second job. An eligible job has one current execution lease. |
| 4–5 | Lease expires before `begin` or a stale worker races reassignment | Requeue work that never began. Refuse stale tokens at `begin` and on result submission. Only the current lease can authorize a new effect. |
| 5 | Worker clock is wrong, wall time jumps, or Karta restarts with live leases | Karta owns lease validity. A restarted or superseded generation cannot start new work using a prior token. A begun attempt with unresolved disposition follows unknown-outcome recovery. |
| 5 | `begin` acknowledgment is lost, worker crashes immediately after `begin`, or a former process may still be running | The same active worker can check the original attempt while its lease is valid. A new worker treats a begun attempt with missing disposition as uncertain. A fresh execution requires evidence that the earlier attempt cannot send or a safe provider idempotency guarantee. |
| 5 | Provider commits, then times out, disconnects, or returns an unreadable response | Keep the effect `unknown`. Use a provider receipt lookup or valid idempotency guarantee. An eventually consistent lookup, elapsed timeout, or lease expiry alone is insufficient proof of no effect. |
| 5 | Provider rejects before work, rate-limits, or gives a retry time beyond the budget | Retry only a definitively unsent operation. Bound hints by the deadline and attempt budget. Preserve the terminal failure when the budget is exhausted. |
| 5 | Matching result is reported twice, or a conflicting result arrives after settlement | Identical reports return the existing acknowledgment. A conflicting report cannot alter the settled outcome. Record operator reconciliation separately. |
| 5 | Reconciler reports confirmed delivery, proven unsent, or inconclusive evidence | Confirmed delivery settles the job. Proven unsent may permit a separately granted execution lease. Inconclusive evidence leaves the job unknown. |
| 4–5 | Provider cannot thread the reply, message exceeds limits, or provider send splits unexpectedly | Report unsupported or failed delivery with typed detail. No silent rerouting or truncation. A partial effect is uncertain unless a provider-specific contract can prove each part. |
| 5–6 | Route or credential revoked while a send is queued or in progress | Fence new starts and cancel or hold queued work. Drain known in-flight results within the bound. Keep an uncertain external result visible without granting another send. |
| 9 | Tool is withdrawn, version changes during a queued call, or supplied destination exceeds the grant | Use the originally admitted schema version only while it remains permitted, and recheck policy at execution. Reject overbroad inputs before the effect. |
| 9 | Agent times out or cancels after an action may have reached the provider | Close the caller's wait and settle or reconcile the action independently. No automatic write replay. Late output cannot satisfy a different invocation. |
| 9 | Provider confirms a write but its returned data fails the action result schema | Preserve evidence of the external effect. Report an invalid tool result separately so the model cannot assume it is safe to repeat the write. |

### Webhooks, removal, package changes, and future recovery

| Slice | Case | Expected behavior |
| --- | --- | --- |
| 8 | The token resolves to a different bot, or an existing webhook owns update delivery | Reject the bot mismatch or report a source-mode conflict. Keep the webhook and pending Telegram updates intact. |
| 8 | Bots, chats, or forum topics reuse numeric identifiers | Preserve the verified bot, chat, and optional topic as distinct source identities. An update cannot select a sibling account, another lead, or a reply target. |
| 8 | Telegram returns a duplicate, an unsupported update, or text from a denied chat | Reuse the stable event ID for duplicates. Record a terminal local disposition for unsupported or denied inputs without starting an agent. |
| 8, 12 | Receipt lookup cannot confirm intake, or Karta returns temporary backpressure | Pause before advancing the Telegram offset beyond the affected update. Surface the reason for explicit operator recovery. Durable inbound buffering and automatic resubmission belong to Slice 12. |
| 8 | Telegram may have sent a reply but its acknowledgment is missing | Preserve the attempt as `unknown`. A timeout or missing response does not authorize another call. |
| 6, 10 | App removal is approved from an old preview or another process reconnects during cleanup | Recheck the selected revision and affected account scope. Persist the cutoff before stopping workers. The connector remains disabled after a restart. |
| 6 | Provider revocation or webhook deletion fails, or a cleanup response is lost | Complete safe local removal independently. Persist remote cleanup status and resource identity. Check provider state before trying a destructive cleanup operation again. |
| 6 | Disable or uninstall before an unknown job is reconciled | Preserve the receipt under retention. Expose its operator disposition. Reinstallation, credential renewal, and re-enable do not replay uncertain jobs. |
| 6 | Disconnect one account sharing an app webhook or secret | Revoke the selected account's grants and local token. Shared resources remain for authorized siblings. Only delete a subscription whose ownership and removal scope are established. |
| 6, 11 | Remove an in-use version or a worker registered from a developer directory | Require detach or version switch for active launch records. Remove only Karta-owned package files. Resolve paths within the managed directory and leave external source, shared runtimes, and ward files alone. |
| 6 | Purge while jobs are active, receipts are retained for dedupe, or a late callback arrives | Require explicit scope and show blockers or unsettled outcomes before deleting. Preserve fencing or a minimal retired identity as required to prevent late events from restoring work. Never reuse a revoked connection ID. |
| 10 | Form help or a diagnostic contains a token, link, or markup | Render untrusted text safely and redact secret values before the payload reaches the UI. Display provenance separately from provider-supplied labels. |
| 11 | Package entry point or removal target escapes the managed root through a path or symlink | Reject activation or deletion before touching files outside the owned package or explicitly registered executable. Keep the previous active version available. |
| 11 | Partial install, missing dependency, invalid descriptor, or failed upgrade | Keep the old version active until validated activation. Recover or discard the staged installation. A rollback keeps account settings and cannot widen grants or duplicate provider subscriptions. |
| 12 | Buffer or filesystem fills before provider acknowledgment, or offline time exceeds the dedupe horizon | Do not claim successful buffering if it failed. Stop automatic replay outside the advertised retention horizon and expose the unresolved input. |
| 12 | Cursor advances while receipt is uncertain, replay order changes, or retry budget expires | Advance only past durably owned input according to the provider cursor semantics. Retry the original identity with bounded backoff. Surface exhausted entries and keep accepted work queryable. |
| 13 | A relay or broker reconnects, redelivers, or partitions | Verify the connector principal again and preserve event IDs and job lease fencing. Transport delivery cannot manufacture acceptance or a confirmed external result. |

## Contract decisions still open

- Data and auth placement for the connector-scoped local surface, including credential storage, approved provider egress, and the boundaries with the current operator API.
- Live-provider retention and dedupe windows, payload and queue ceilings, lease and retry limits, and the operator workflow for resolving `unknown`.
- Compatibility and migration for setup schema, descriptors, and runtime wire versions. Freeze a required subset first and version extensions for optional action and provider features.
- The first live deployment's acknowledgment and loss budget. If it cannot tolerate pre-admission loss, move slice 12 ahead of that deployment rather than advertising reliability the initial profile cannot provide.

Use deterministic clocks and crash injection for state transitions. The integration suite should drive the real daemon through two independent workers with fake providers. Each crash test checks the durable event, run, job, and external effect counts separately. Opt-in live tests use explicitly authorized test accounts after the local conformance slice passes.

### Remote browser visibility

The read-only `GET /api/connectors` endpoint follows the ordinary daemon bind policy and returns app IDs, labels and whether any registered connection is enabled under current lifecycle policy. Account identifiers, grants, setup values and lifecycle receipts stay within the local operator API. Remote browser users can refresh the list and request mobile activation access. The local operator compares the public request code and approves one browser for up to eight hours. Only the approved browser can list activation offers or start an eligible installed worker. The daemon stores only the credential verifier in memory, binds it to the original peer and origin, and revokes it on restart or operator command. Other connector management stays on the host.

### Installation and usage

Local package review advertises a managed activation offer when a trusted read-action package can start directly. The installation confirmation defaults to enabling that package, with explicit agent and scope approval. The daemon records the reviewed installation first, starts the worker, and returns the activation outcome. Repeating the same approval returns its recorded result. A failed start leaves the installed package available for retry. The connector workspace shows the pinned package version and README.md usage guide, with the Markdown treated as untrusted package content. Packages without a README remain importable and show available grants and setup guidance.
