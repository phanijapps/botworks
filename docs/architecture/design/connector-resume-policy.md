---
id: docs.architecture.design.connector-resume-policy
title: Connector lifecycle and automatic resume
type: design
area: architecture
status: active
summary: When a connector may start again by itself: the automatic-start ledger, the revalidation of its binding, and what fences resumption.
tags: [reference, connector, hooks, prompts, providers, contract]
updated: 2026-12-19
---
# Connector lifecycle and automatic resume

**Status — Implemented for the managed local read-action profile on Linux.** Follow-up to [Connector UX Spec v1](connector-ux-spec-v1.md) and the managed local worker profile in [Connector Spec v1](connector-spec-v1.md). This proposal changes the meaning of the user's Enable action for supported managed connectors and defines restart recovery. The initial deliverable is Echo and other existing trusted local read-action packages.

## 1. Problem and desired behavior

The user installs Echo, selects an agent, enables it, and successfully invokes its action. Closing and reopening Karta leaves Echo installed but disabled. Every reopen requires another agent selection and activation confirmation, even when the user has changed nothing.

This is a consequence of the current implementation. `ConfigureManagedWorkers` disables previously active managed registrations before opening the worker listener. `StopManagedWorkers` cancels and waits for children. `waitManaged` calls `disableManaged` on every exit, including normal shutdown, and removes the credential while advancing the generation. The same registration bit describes user intent and worker authority. [Current managed runtime](../../../daemon/connectorworker/managed_runtime.go) · [Current restart instructions](../../development/connector-workers.md).

The existing credential revocation and generation fencing are correct. Preserve them. Store an independent durable instruction to resume an approved connector, then reconcile that instruction against the current package, assignment, lifecycle restrictions and runtime prerequisites.

**User outcome:** enable once, use across ordinary restarts, and disable once to keep it off. A connector that cannot run explains why and retains its settings.

## 2. Decision and scope

| Option | Assessment |
| --- | --- |
| Keep the current enabled bit and reuse the previous worker credential | Reject. A stale child or credential could regain authority, and readiness would be reported before the new worker negotiates. |
| Preserve configuration only and prompt on every boot | Retain as an opt-in manual mode. It creates avoidable repeated work as the default. |
| Persist desired state and exact execution approval, issue fresh authority per start | Recommended. User intent survives while each worker lifetime remains independently fenced. |

Enable is durable by default for eligible desktop-installed managed connectors. The activation confirmation exposes **Start automatically when Karta opens**, checked by default. Unchecking it authorizes the current activation only. The connector's settings can change the startup policy later.

Automatic resume is limited to the existing managed local read-action profile on Linux, where the guardian can observe worker exit without reaping its leader before process-group cleanup. Other supported Unix platforms retain manual activation. Its package descriptor has no provider credentials, OAuth, inbound event source, or write effects. It may use Python, Node or native code as currently supported. A package is trusted code under the operator's account and its integrity anchor identifies reviewed bytes. Persistent approval authorizes repeated execution of those bytes. Record the resolved interpreter path and executable identity at approval, revalidate it on each start and require review if it changes unexpectedly. An operator-approved runtime upgrade may renew that binding. Dependency and operating-system library trust remain part of the trusted local runtime environment.

Future provider-backed or event-driven connectors can implement the same supervisor interface with profile-specific prerequisites. SMTP sends, Telegram polling, webhook registrations, OAuth refresh and provider-side subscription renewal require separate approval and recovery contracts. They are outside this release. External/operator-managed launches keep their current ownership and reconnect behavior. The supervisor never installs missing runtimes, dependencies, updates or packages on boot.

## 3. State contract

Keep three independent dimensions per managed connection.

| Dimension | Values | Meaning |
| --- | --- | --- |
| Desired state | enabled, disabled | Durable user preference. An enabled connection may temporarily be unavailable. |
| Startup policy | automatic, manual | Whether desktop approval permits a fresh worker lifetime on Karta startup and recovery from an unexpected exit. |
| Runtime state | stopped, starting, ready, stopping, retry_wait, attention_required | Observed state and current generation. Ready requires a valid current manifest and matching effective action grants. |

An app pause is a separate overlay on all its accounts. A connection retired by disconnect, remove, purge or launch detachment is ineligible for resume. Individual enable intent is preserved through app pause. App resume lifts only that overlay and reevaluates previously enabled automatic connections. Individually disabled accounts stay disabled.

Persist an operator-owned approval record for each connection in the connector lifecycle ledger through an engine-independent repository interface. Use the current SQLite adapter to implement its transactions. Approval includes:

- Connection, app and launch identity, managed profile version, the approved package source revision, exact tree digest, manifest digest, runtime declaration, and resolved interpreter/executable identity.
- Selected agent name and immutable agent registration ID, ward identity where applicable, exact scope and operation/version grant set with definition hashes.
- Desired state, startup policy, monotonically increasing intent revision, approval timestamp and safe origin (desktop or authorized operator).
- Bounded retry accounting and most recent safe failure reason, including the intent revision to which the attempt belongs.

Store no runtime token plaintext, OAuth bundle, provider values or user input in this record. Keep registration and authority files as the existing generation and credential-verifier store. Keep package files and approved source anchors in their existing locations. Runtime process handles and negotiated manifests remain daemon-lifetime memory.

The ledger record is the source of truth for automatic execution. The effective registration remains the source of truth for current worker admission. A positive desired state alone conveys no action or event authority. Every managed manifest, event intake, claim, begin, result, action discovery and invocation path must check the current daemon ownership, generation, intent revision, effective policy and bound activation permit under the admission guard. The permit can be derived from current durable enabled intent or from a separately authorized one-shot current-lifetime activation. A failed credential deletion cannot restore authority. Preserve the existing narrowly authorized drain and terminal receipt recovery semantics after cutoff. After a restart, the old managed credential is always invalid. Inventory exposes both intent and readiness. Preserve existing public enabled semantics as effective connection authority and extend status fields compatibly.

### Existing installations

The current registration cannot establish whether the user wanted repeated execution. On upgrade, import existing package and grant metadata into the UI without inferring automatic approval from `Enabled`, `Managed`, or past action grants. Offer a one-time activation confirmation with automatic startup preselected. A legacy package without a daemon-owned full tree anchor requires a fresh reviewed source (or an explicit review and pin of its currently installed tree under the existing trusted-local disclosure) before granting automatic startup. A manually approved legacy launch remains available according to current behavior. Never silently repin changed files.

Pin agent registration identity through the existing agent authority seam, extended as needed. Legacy agents without immutable IDs require migration via the registry's existing identity allocation path before persistent approval. A deleted and recreated agent with the same name or a changed ward identity cannot inherit approval. Changes to ordinary agent instructions do not themselves revoke the grant, but current tool allowlists, ward policy and eligibility remain enforced.

## 4. Architecture and reconciliation

```mermaid
flowchart TD
    UI["Desktop / approved operator"] -->|Enable, disable, startup policy| L["Lifecycle service"]
    L --> S["Durable intent + lifecycle cutoffs"]
    S --> R["Managed worker supervisor"]
    B["Daemon startup / listener ready"] --> R
    R --> V["Revalidate package, agent, grants, owner and work"]
    V -->|Eligible| G["Fresh generation + credential verifier"]
    V -->|Blocked| E["Attention required + reason"]
    G --> W["Owned worker process"]
    W --> M["Current manifest negotiation"]
    M --> A["Ready / action admission"]
    W -->|Exit| R
    L -->|Cutoff or disable| R
    R --> I["Inventory and status projection"]
    E --> I
    A --> I
```

### Boot

1. Acquire exclusive daemon ownership of the canonical home before any durable mutation, including orphan-run recovery. Reuse any verified home-lock mechanism if available. Add a private OS-held lock otherwise. A second daemon using that home must fail before sweeping live runs or touching registration and connector state. Resolve symlink aliases to the same home identity. Separate homes remain independent.
2. Open the lifecycle ledger and registration. Validate authority history, clear old managed credentials and manifests, advance generation as required and reconcile old work. If a write or durable read fails, fence managed admission and report attention required. Do not perform a best-effort start from a stale snapshot.
3. Establish a functioning loopback worker listener and prepare the agent registry, policy resolver and package verification dependencies. Only then schedule automatic starts outside the synchronous general API startup path. Inventory can show Starting and the application remains usable.
4. For each enabled, automatic, supported connection, capture the intent revision. Validate exact approval, package bytes and launch profile, current agent identity and grants, lifecycle overlay, retry allowance, owner isolation and unresolved work. Launch one process for that connection with a fresh generation greater than registration, authority history, cutoff and accepted work high-water marks.
5. Revalidate intent revision and policy inside the existing worker authorization mutex before registering the new generation and before admission. Require the current worker to negotiate all approved actions within the existing manifest timeout. Only then mark it Ready. Failed negotiation revokes the generation.

A new generation cannot be obtained by incrementing past a user Disable or retired cutoff. Only a new explicit desktop enable revision or an approved app resume can overcome the applicable reversible restriction for automatic execution. A separately confirmed current-lifetime mobile start can issue a temporary permit above a reversible connection cutoff without changing durable desired state, provided the app and launch are available. Its permit is bound to the observed intent revision and revoked by later lifecycle mutations. No temporary permit can override retirement or an app pause. Each activation and reconciliation attempt is idempotent for the intent revision and current process. One connection cannot start twice because of concurrent desktop, API, mobile or timer requests.

### Shutdown and failure

Normal daemon shutdown closes the supervisor to new starts, cancels retry timers, fences admissions, settles in-flight managed work according to the job rules, revokes current credentials and joins children before the ledger closes. Desired state and startup policy remain durable. Worker cleanup must be conditional on its own generation and intent revision, so an old exit cannot disable a newer worker.

Unexpected worker exit revokes its current authority and moves the connection to retry_wait or attention_required. For previously approved automatic connections, propose up to three retries in a recovery episode with 1, 5 and 30 second delays, jitter and a small global startup concurrency limit (proposed four workers). Persist retry consumption and the next due time before launching. An interrupted start counts as a failed attempt. A clean stop after successful readiness does not consume the crash-retry budget. Exhaustion latches attention_required until explicit operator retry. Reset the budget only after ten minutes continuously Ready or explicit operator retry. A daemon restart or wall-clock discontinuity cannot reset the budget. Reconstruct a bounded delay on boot from persisted due time and use monotonic timers within the running process. Permanent errors such as package mismatch, missing agent, unsupported runtime or user revocation require explicit recovery. Manual policy does not auto-retry.

The current Unix launcher creates a process group and kills it during cooperative shutdown. It has no demonstrated recovery guarantee for an abrupt daemon crash or a surviving descendant. Before enabling unattended recovery, add and test a host-specific supervisor/lifetime mechanism that prevents two managed process groups for one connection, including after abrupt daemon death. An existing process must be identified by a verified lifetime identity and a safe ownership mechanism, never PID alone. If ownership or termination cannot be established, retain the blocked state and require recovery. Do not silently attach to a prior process or issue a credential to it. A platform without verified containment remains manual-only. This protection addresses overlapping lifetimes and accidental orphan processes of trusted packages. It does not create an OS sandbox for code running under the same operator account.

### Work recovery

Never transfer an old execute lease or action invocation to the replacement generation. A queued or leased-but-unbegun managed action whose execution is interrupted becomes cancelled or result_unavailable with a durable receipt. A begun read with a lost outcome becomes result_unavailable. A committed result remains the outcome of its original invocation. A new authorized agent request creates a new invocation. These rules preserve the existing no-automatic-repeat safety for reads and avoid silently reissuing a provider effect in later profiles.

Reconcile previous managed-generation work before allowing the new generation to accept jobs. If the ledger cannot establish a safe disposition, block startup. For future inbound events preserve accepted receipt identity, session ordering and admission evidence. Provider effects with unknown delivery remain fenced for explicit reconciliation. Automatic worker restart never means replaying an inbound event or outbound provider call.

## 5. Mutations and crash consistency

The registration file and lifecycle ledger are separate durable stores. Do not assume a cross-store transaction.

- **Enable:** validate and commit the exact durable intent and approval before publishing a fresh registration or starting a process. A lost response can be recovered by reading desired state and the operation receipt. A crash after automatic approval and before launch makes it pending on next boot. A manual or mobile one-shot start uses a current-lifetime permit, and its unfinished start never becomes pending for a subsequent boot. A crash after generation publication and before process start must revoke that generation and reconcile the same approved intent.
- **Disable / disconnect / remove / uninstall / purge:** mutate durable intent (or retire it) and applicable cutoffs in the same lifecycle transaction. Stop the current generation after commit. A crash before stop cannot revive it. Remove/purge retain retirement tombstones, and a recreated ID requires a new identity and explicit review.
- **App pause / resume:** commit overlay and cutoffs transactionally. Resume retains the original per-account desired states, and only eligible automatic connections schedule starts. Preserve siblings. Existing app Enable removes the pause flag but does not create a managed child, so its behavior must be extended deliberately.
- **Change startup policy:** compare intent revision, change only requested policy, fence pending retry callbacks for that revision. Choosing manual while Ready keeps the current worker until exit. Choosing automatic for a disabled connection does not enable it.
- **Agent/grant reassignment, package update, rollback:** require the established stopped/drained workflow. Invalidate or replace the previous approval before swapping registration or files. An updated or retained revision does not inherit automatic execution merely because the connector ID matches. Review confirmation can bind a new approval with the same agent and scope explicitly shown. Stale timers and late process exits cannot affect the new revision.
- **Concurrent enable and disable:** lifecycle mutex plus ledger compare-and-swap provides a single linearization point. Disable wins over an already scheduled start by invalidating its earlier revision. If explicit enable linearizes after disable, that is a new user decision. Any attempt that has already started before disable commits is fenced and stopped by cutoff.

The lifecycle store requires a small typed interface for intent read/list, revision-bound mutation and retry transition. Its implementation joins existing cutoff transactions. Keep storage engine details inside the SQLite adapter. Registration and package verification remain in the worker package, process orchestration in a small supervisor, API handlers in the daemon server, and UI reads generated endpoint types.

## 6. UX and API proposal

On the selected managed account expose the durable startup policy beside the Enable/Disable action. The current connection status and worker condition remain distinct.

| Situation | UI |
| --- | --- |
| Installed, never enabled | Disabled · Enable |
| Automatic and ready | Enabled · Ready · Starts automatically |
| Automatic and starting | Enabled preference · Starting · Disable |
| Worker retry scheduled | Recovering · Next retry time · Disable |
| Startup blocked | Attention required · safe reason · Retry or Review package |
| Explicitly disabled | Disabled · Enable, with remembered assignment if still valid |
| Manual policy after restart | Stopped · Start connector |
| Current-lifetime mobile start with durable Disabled | Running temporarily · Off on next restart |
| App paused | Paused · Resume app |
| Disconnected or removed | Disconnected / Removed, no startup control |

The Enable confirmation displays the agent, scope, approved revision and automatic startup option. Disabling makes the preference durable and does not delete configuration or package files. Retry respects the current approved intent or asks for a new explicit approval if the trust binding changed. Status changes include a short screen-reader announcement and preserve focus. A worker failure is visible when the user next opens Connectors, including a useful safe reason and recent attempt time. App startup does not require the user to open this workspace.

Extend the production OpenAPI in the implementation phase. Proposed fields on operator inventory are `desired_state`, `startup_policy`, `runtime_state`, `runtime_reason`, `intent_revision`, `last_attempt_at`, `next_retry_at`, and a generation or safe operation receipt. Include explicit durable startup choice in activation/install approval. Add revision-bound startup policy and retry operations or reuse a matching existing lifecycle operation with equivalent semantics. Derive all status from durable intent, current policy and observed current-generation readiness, never infer it from author metadata.

On desktop, automatic startup approval is local operator authority. Approved mobile activation can start a previously installed eligible connector under its existing mobile grant, but only through a current-lifetime permit. It cannot change desired state or startup policy, reset a crash budget, or create or widen persistent approval. For a connector with persistent approval, a mobile start must match the approved agent, scope and package binding. A different selection requires desktop review. A disabled connector may be explicitly started temporarily by mobile under its matching binding, while its durable desired state remains disabled. The UI shows the temporary start distinctly and the next boot remains stopped. A newly committed Disable revokes temporary permits as well. A legacy connector with no durable approval may still use the existing one-shot mobile activation path. Mobile browser approval itself remains peer/origin-bound, expires and clears on daemon restart. Ordinary mobile summary can project a safe desired/runtime status after contract review, without revealing assignments, configuration or credentials. No auto-start decision depends on a browser session or on the UI being open.

## 7. Edge cases and acceptance tests

| Scenario | Expected behavior |
| --- | --- |
| Clean close, reopen, system reboot | Previously approved automatic Echo returns Ready on a fresh generation with the same grant. Prior credential fails. |
| Installed stopped, manual mode, never approved, legacy migration | No process starts without the specified initial approval. |
| Kill daemon before or after credential publish, process spawn or manifest | Reconcile at each crash point, reject all stale tokens, never start a second owner, reach Ready or Attention required. |
| Old descendant survives, stale PID reused, dual homes/daemons | Ownership fence prevents competing supervisor. No arbitrary PID kill. Unrelated homes remain independent. |
| Worker exits instantly, hangs before manifest, crashes after Ready | Revoke current authority, bounded retry with persistent budget, terminal attention state when exhausted. |
| Listener unavailable, occupied port, missing runtime, unsupported platform | Karta serves general UI, connector shows accurate blocker. No installation or fallback transport. |
| Tampered file, symlink escape, missing README/manifest, corrupted registration | Existing package-path and integrity validation fail closed. Repair requires a valid approved tree or a fresh review. |
| Package changed between initial verification and exec | Execute from verified owned snapshot with no substitution window, or fail closed. Test changed executable and symlink cases. |
| Agent deleted, recreated with same name, moved, no longer eligible, local-only | No inherited approval or widened policy. Live action admission continues to enforce actor, root, scope and local-only rules. |
| Enable response lost, repeated identical request, concurrent enable | One operation and one generation. Repeated approval reads status, no duplicate child. |
| Disable during start, retry, shutdown or old manifest | Durable intent and cutoff win. No new admission or restart. Late callbacks cannot change newer state. |
| App pause with two enabled accounts and one disabled account | Stop affected workers. Resume only previously enabled automatic accounts. Keep individually disabled account off. |
| Disconnect, uninstall, removal, purge, rollback and version replacement | Retired or changed approval cannot resume. Explicitly reviewed compatible replacement can bind fresh approval. |
| Configuration/ledger read error, disk full, failed registration write | No new authority. Retry safe persistence where possible, expose attention and preserve user intent. |
| Old generation queued, leased, begun, committed result | Durable dispositions, no implicit rerun, stale delivery refused. |
| Browser ticket revoked or expired | No new browser activation admission. Desktop-approved persistent policy can continue independently. |
| Mobile one-shot start after durable Disable, different agent or changed scope | Temporary exact binding may start under valid mobile approval, never on subsequent boot. Changed persistent binding requires desktop review. |
| Interpreter path changes or runtime binary changes after update | Block automatic start, offer runtime binding review. |
| Restored stale backup or rollback of authority history | Inconsistent intent, registration or high-water mark blocks launch. A consistent rollback of every local record is indistinguishable from its original state without an external monotonic anchor. Provide an explicit restore/recovery mode that suppresses automatic startup until reapproval, and require it in the documented home-restore procedure. Detectable mismatches fail closed. |
| High worker count, repeated crashes, clock discontinuity | Global concurrency bound, persistent attempt budget, no immediate retry storm. Use monotonic process timers plus persisted bounded recovery state. |

Verification includes fault injection at every durable commit/start boundary, actual child process tests with separate daemon lifetimes, stale credential/lease conformance, generated contract clients and desktop/mobile browser tests. Use disposable homes and simulated workers. The release demonstration imports Echo, selects an agent, calls it, restarts Karta, invokes it again without re-enabling, then disables it and proves another restart leaves it off.

## 8. Implementation sequence

| Slice | Work and exit condition |
| --- | --- |
| R1 — Durable intent contract | OpenAPI fields and approvals, ledger interface and transactional cutoff integration, migration, identity binding. Tests prove a crash after approval preserves intent and explicit disable survives restart. No automatic worker starts until R2. |
| R2 — Safe boot and shutdown | Supervisor ownership, previous-generation and old-work reconciliation, package/agent/runtime revalidation, intent CAS, pause/resume and disable fencing, update/rollback invalidation, exactly one fresh launch, bounded readiness timeout. Actual two-daemon-lifetime Echo test passes. Unsafe platform or orphan recovery remains blocked. |
| R3 — Failure recovery and fault injection | Persistent bounded retry budget, deeper concurrent mutation and interruption testing across all lifecycle operations. Prove no duplicate work and no resurrection after cutoff. |
| R4 — Operator UX and release | Default automatic startup choice, intent/readiness projection, status and retry controls, mobile behavior, documentation, native desktop and real product conformance. Release with installed Echo end-to-end restart and disable demonstrations. |

Build R1 through R4 in dependency order behind a disabled-by-default implementation gate. Enable the feature publicly only after R4 and the cross-slice safety tests are complete. R2 already requires cutoff races, old-work recovery and approval invalidation. R3 adds automatic crash retries and comprehensive fault injection. R4 completes the visible feature and migration journey. Future managed provider profiles use the same desired-state contract when their own setup, continuity and provider-effect policies are implemented.

## 9. Review and approval

The approved implementation updates the repository constitution's connector execution rule to record sustained desktop approval of an exact managed profile, retaining generation-scoped credentials, local storage and mobile authority limits. Update the product contract, implementation and worker authoring guide in the same change. The user-facing test is successful use after an ordinary restart without another approval, with durable Disable respected.
