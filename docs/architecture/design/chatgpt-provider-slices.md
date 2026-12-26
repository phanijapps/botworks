---
id: docs.architecture.design.chatgpt-provider-slices
title: Provider cards and ChatGPT sign-in
type: design
area: architecture
status: active
summary: The ChatGPT plan provider cut into implementation slices, each with its scope and its acceptance.
tags: [reference, prompts, providers, chat, desktop, frontend]
updated: 2026-12-19
---
# Provider cards and ChatGPT sign-in

Status: slices 01–13 are implemented on the feature branch. ChatGPT accounts are managed from the local host. Account-specific model lists and the common stateless Responses transport serve Quick Chat and Eino; plan usage requires an explicitly selected eligible model. Slice 14 requires user-authorized live sign-in and a smoke test with an eligible ChatGPT account.

## Visual review

The current live Settings → Providers screen has three configured providers (Ollama, OpenRouter and Z.ai). The vertically stacked provider selectors sit above a duplicate, read-only form for the selected provider. The operational buttons are below the fold on desktop and substantially farther away on mobile. Credential state is presented as two badges on each row, with the same information again in the form. Add provider is hard to discover.

Artifacts already supplies the visual pattern: a restrained bordered card, dedicated content surface, short title and secondary information, small independent actions, consistent spacing and responsive grid. The Providers page belongs to the same product family and uses this pattern for connections.

## Proposed provider library

Retain Settings navigation and the existing Providers destination. Replace the selected-provider form with a card grid.

```text
Providers                                         + Add provider
[ Search providers…                                      ]

┌─────────────────────────┐  ┌─────────────────────────┐
│  Ollama                 │  │  OpenRouter             │
│  Local · config.yaml    │  │  Cloud · API key        │
│  Models:  …             │  │  Models:  …             │
│  View     Refresh       │  │  Edit     Refresh       │
└─────────────────────────┘  └─────────────────────────┘
┌─────────────────────────┐  ┌─────────────────────────┐
│  Z.ai                   │  │  ChatGPT                │
│  Cloud · API key        │  │  Account · Connected    │
│  Models:  …             │  │  Models:  …             │
│  Edit     Refresh       │  │  Edit     Refresh       │
└─────────────────────────┘  └─────────────────────────┘

Model metadata                                    Details ▾
```

The ChatGPT entry above illustrates a successfully connected account. The installed grid only contains saved connections. Add provider opens a chooser for ChatGPT, local AI service and API-key/compatible service. After successful sign-in, the ChatGPT card displays a user-recognizable account label and actual connection status. The page uses the conventional header action, with an empty-state prompt if no connections exist.

- Reuse Artifacts spacing, background, border, radius, type scale and action treatment. The provider card is compact: service icon/wordmark and title in the upper region, factual connection metadata underneath and a consistent action row. Use real service marks only when supplied or permitted; fall back to a neutral server icon. No empty 145 px preview area.
- Three columns where space permits, two in narrower Settings content, one on phones. Size by available content width, avoiding a second sidebar. Keep actions visible and reachable with touch-sized targets.
- Never infer availability from stored API credentials. Show credential readiness, cached chat-model count where available, and the latest explicit connection-test result. Unknown counts and reachability stay unknown. A failed refresh retains prior cached models and shows the failure against that connection.
- Use existing catalog reads for counts. The global metadata catalog has its own compact disclosure with existing refresh action and provenance. Expanding it does not trigger network traffic.
- Search matches provider and account names. Card actions and any confirmation use provider name and the current operation generation rather than list index. A managed rename creates a new lookup key; the active editor follows the returned identity. The account-backed connection adds a stable registration reference.

### Dialog behavior

Edit opens the existing accessible Modal pattern in compact form on desktop and a full-height scrollable sheet on narrow/short viewports. Header and footer remain visible; only the fields scroll. The form remains in the dialog through validation or a save error. Cancel closes cleanly, restores the initiating control's focus and confirms discarded changes only when dirty.

For managed providers, the dialog exposes name, connection address, credential method, then optional advanced locality and catalog settings. Existing key credentials are represented by status only; the replacement field stays blank and the stored key is retained unless changed. Refresh models is the primary card action. The existing Test connection operation also fetches and warms the catalog; retain it in Details for diagnosis, with truthful feedback about its effect. Both operations use the existing successful discovery behavior. A model list is searchable inside Details, with per-model context window labels. Show the existing source fields read-only for providers managed in config.yaml. Remove is available only for eligible managed providers, in a separate confirmation whose text identifies the affected provider. Add and Edit share a provider editor. Onboarding keeps its guided interaction and reuses validation and authorization logic where appropriate.

For ChatGPT, the editor displays the account and connection state, available model count, Reconnect, Manage usage, Disable/Enable and Disconnect. Use the official branded sign-in button within the Add provider choice. The endpoint is fixed and credential fields are replaced by the account flow. Multiple connections can have separate labels and registrations. Sign out of an individual connection and preserve the other accounts.

### Material states

| State | Behavior |
|---|---|
| Loading | Stable card skeletons |
| Empty | One Add provider action |
| Daemon unavailable | Retry; retain last known list if present |
| Credential missing or keyring unavailable | Precise card status and Edit/Retry |
| Failed test or refresh | Per-card message, previous successful catalog remains |
| Waiting for ChatGPT consent | Browser instructions, Cancel, and status polling |
| Authorization denied or expired | Clear recovery action; existing connection retained, no incomplete new connection |
| Identity verified, plan permission absent | Keep the registration, show Plan usage disabled and Enable plan usage through reconsent |
| Plan usage limit reached | Pause new plan calls for the registration; show Manage usage and retry when permitted, with no invented reset time |
| Temporary auth/network failure | Preserve credentials and show bounded retry |
| Disconnected, revocation unconfirmed | Locally disabled, remote revocation status explicit, link to ChatGPT settings |
| Connected | Account-specific catalog and explicit model selection |
| Disabled or signed out | Unavailable for new runs and picker choices; reconnect/enable control; retain historical chat labels |
| Long names or many providers | Responsive wrapping, search, no horizontal document scroll |

## Atomic sequence

Complete the work and verify each slice before starting its dependent next slice. A UI-only change may ship before ChatGPT support. A service capability is exposed in normal UI only when its corresponding backend behavior is complete.

| Slice | Scope and ownership | Exit proof |
|---|---|---|
| 01 — Provider card library | UI only. Introduce provider-card presentation, search, top-level Add, explicit View/Edit, compact metadata section; reuse current APIs and dialog | Three real providers render; create/edit/test/refresh/delete still work; config-backed provider view is read-only; mobile and desktop screenshots |
| 02 — Editor and feedback | UI only. Isolate ProviderEditor/ProviderDetails, use shared Modal for confirmation, bind results to provider ID and operation generation, preserve dirty draft; onboarding retains existing flow | Cancel/Save/error/focus/reorder race tests, failed refresh keeps old catalog; keyboard/touch and no overflow |
| 03 — Account contract | Contract-first: account references, connection kind, status, authorization start/poll/cancel, disable and disconnect; generated clients; reserved account-backed provider kind and daemon readiness fence; update constitution for host ID, keyring bundles, authorized official endpoint egress and enrollment authority | Existing provider/config round-trip tests; provisional account kinds excluded from normal model listings, routing and CLI/schedule admission until runtime is ready; generic CRUD and hand-edited config/watcher paths cannot change endpoint, authentication or registered identity |
| 04 — Registration storage | Persist stable host ID and immutable registration ID, verified-account mapping and keyring credential bundle; crash recovery and compensation; per-registration generation | Two registrations with identical emails stay isolated; crash tests at keyring/manifest boundaries and platform keyring capacity check, no plaintext credentials or network at boot; preserve qualified historical IDs |
| 05 — OAuth sign-in | Bounded host loopback callback, PKCE, nonce, state, issued client ID, verified claims and plan permission; local host system-browser handoff | Simulated issuer success/denial/replay/expiry/cancel; exact callback URI and trusted issuer; publish only after validation; valid identity without plan permission persists a disabled registration; explicit reconsent reuses issued client ID; authorization URL containing ID-token hint never crosses the general API |
| 06 — Renewable lifecycle and admission | Per-registration token broker, serialized rotation and generation-bound authorization per HTTP round; reconnect, durable disable and revoke; audit all existing request entry points | Concurrent refresh uses latest token; restart resumes valid account; passive status never refreshes; disable/revoke cancels active model requests and fences new admissions; no paid fallback; child stays bound to parent's registration; classify terminal refresh errors, transient errors and confirmed versus unconfirmed revocation |
| 07 — Account catalog | Decode account-specific slug/display-name/visibility, correct provider identity and cached catalog, error semantics | Hidden model excluded; switching account never reuses other account catalog; delete/recreate or rebind during discovery cannot publish a stale result; explicit refresh, no inference |
| 08 — Responses transport | Typed stateless request, SSE completion/usage, cancel and failed/incomplete/partial stream handling; fixed endpoint; transport-only tests; define replay-data contract and namespace mapping | Mock official endpoint verifies mandated fields, full terminal response, token refresh boundaries, EOF/duplicate deltas, typed quota errors, registration-wide pause and no credential forwarding; optional early user-authorized real text/tool protocol smoke before Eino work |
| 09 — Quick Chat text | Route through existing ChatClient and token broker, preserving chat history and Timeline/SSE | Real product against simulated Responses endpoint streams complete text; cancel works; prior API-key behavior unchanged |
| 10 — Quick Chat tools and context | Tool call/result translation, call/item IDs, private versioned per-registration replay items and compaction, supported attachments, context and usage | Multi-round local bash call completes once, correct result pairing, partial arguments never executed, retry does not duplicate effects, each outbound round revalidates connection lease |
| 11 — Eino adapter | Thin ToolCallingChatModel bridge over common transport; ward and subagent runs, routing, cancellation and tool-free final round | Named agent and delegated work complete through mock Responses; local-only policy refuses cloud model; eventbus evidence and no second tool runner |
| 12 — ChatGPT card and onboarding | Add ChatGPT chooser, official host browser sign-in, polling, reconnect/disable/disconnect; shared account authorization component for novice entry point | No secret in webview; card transitions, cancellation, account switch; phone shows host authorization guidance; existing setup preserved |
| 13 — Model picker and usage | Open the daemon readiness gate after runtime checks; show plan-qualified names in existing model picker with current/recent history and account separation; link to ChatGPT usage management | Search/group/filter correct, disabled and expired selections produce actionable recovery, no auto-switch to paid model, scope and quota errors visible, explicit reconsent and accurate revoke status |
| 14 — Release acceptance | Live user-authorized sign-in and smoke test, desktop/WebKit and browser/mobile parity, build/restart and broader regression | Account-specific catalog, minimal answer and tool-backed ward chat pass; no live network in automated tests; relevant contract and package verification and reviewer closure |

Slices 01–02 are one separately releasable UI milestone. Slices 03–11 establish account and runtime functionality behind the existing provider contract. Slices 12–13 expose the complete journey. Slice 14 validates it under a real eligible account.

## Review gates

- ChatGPT authorization is provider authorization only. It should never change the Botworks authentication or permissions of a browser client. Configure from the local daemon host. The daemon launches the system browser locally (or returns a sanitized instruction to an operator on a headless host); an authorization URL containing an ID-token hint never crosses the general API or WebView. Use a dedicated 127.0.0.1 listener with a fixed callback path, validated state and exact redirect URI. The system launcher omits optional ID-token and email hints so credentials and personal identifiers stay out of process arguments. Returning sign-in selects the existing issued client ID and verifies the same subject. Explicit consent uses the supported OAuth consent prompt. A recoverable code exchange retries once with fresh state, nonce and PKCE and the same issued client. If an operator bearer is configured, the local setup UI needs an explicit secure operator authorization handoff or input; an ordinary loopback WebView is not sufficient. A remote browser uses the existing approved transport and never receives OAuth credentials.
- The official plan flow accepts only the documented API origin and stateless Responses requests. Treat explicit quota exhaustion as a terminal recoverable error and pause new requests using that registration across concurrent, interactive and scheduled routes. Use only service-provided retry information; resume through an explicit recovery action when a reset is unknown. Retain unsent/recoverable work, and avoid repeated requests or hidden API-key substitution. Valid identity without the direct plan scope retains the registration in a plan-disabled state for explicit reconsent. Transient refresh and service failures preserve credentials; terminal refresh failures clear unusable tokens and require reauthorization. Disconnect clears local authorization and reports whether remote revocation was confirmed.
- Provider cache eligibility is distinct from model metadata and credential readiness. A daemon readiness fence introduced with the first account contract keeps provisional connections unavailable to ordinary model listings, routing, CLI and scheduled jobs until the completed runtime is enabled. This fence also applies to restoration from persisted catalogs. A signed-out or disabled connection becomes unavailable immediately even if its old cache remains on disk. Existing history keeps the recorded qualified model. Scheduled/background routes must respect the same admission decision.
- Map system instructions to the supported instructions/developer role. Send required history as an input array, omit previous_response_id and unsupported request fields, map only supported options, and group local function tools as required by the official plan protocol. Preserve distinct item and call IDs; publish tool calls only from validated terminal responses. Define private, versioned per-registration replay data before implementing tool rounds because the current chat message representation drops provider reasoning on serialization. Retain encrypted reasoning items only if required for stateless replay, within the existing conversation storage rules and compaction boundaries, and exclude them from public SSE and API responses. Do not imply access to ChatGPT conversation history or hosted tools.
- Provider credential edits and authorization callbacks must be fenced by the current immutable connection identity and generation, including provider deletion or account switch while a refresh is pending. Account connections use immutable registration identities and distinct generations. Generic CRUD cannot rename or rebind their account identity, edit their fixed origin or change their auth method; explicit account lifecycle operations handle those changes. Persist a manifest of nonsecret references only after keyring provisioning, and reconcile/compensate partial commits after interruption. Verify bundle size on Linux Secret Service, macOS Keychain and Windows Credential Manager. If a complete bundle cannot fit in one protected item, use generation-addressed protected entries and an atomic manifest pointer with orphan reconciliation. Reuse the daemon home lock to establish single-process renewal ownership. Replace the credential bundle atomically so rotating tokens and metadata cannot diverge. Tests must simulate crashes between keyring and manifest writes. The current provider store resolves credentials under its global mutex; move OAuth network renewal outside that mutex and fence the commit with a per-registration generation. Status and model eligibility reads may consult cached status without triggering token exchange. Eino currently captures bearer tokens during model construction, so the plan adapter must obtain authorization for each outbound round, including delegated rounds, and preserve the original registration binding. A new registration receives a new connection identity. An explicit selection changes the active/default connection without rebinding an old qualified model. Audit Quick Chat, research/delegation, attachment and draft paths, background skill semantics, scheduler, and fallback/cheapest/default selectors for actual admission and consumption.
- Use a reusable presentational card with locally owned actions. Split the editor and account flow at component boundaries; share existing Modal and Settings primitives. Do not add another provider registry, separate model picker, generic card framework or separate Responses implementation for Eino.

The external requirements are documented in [OpenAI registration](https://developers.openai.com/siwc/token-sharing-open-source/sign-in), [accounts](https://developers.openai.com/siwc/token-sharing-open-source/profiles-and-sessions), [models and inference](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference) [preview limitations](https://developers.openai.com/siwc/token-sharing-open-source/preview-limitations), and [errors and recovery](https://developers.openai.com/siwc/token-sharing-open-source/errors-and-recovery).
