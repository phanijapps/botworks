---
id: docs.architecture.design.connector-ux-spec-v1
title: Karta Connector UX Spec v1
type: design
area: architecture
status: active
summary: Karta Connector UX Spec v1: the outcome and boundaries of the connector screens — import, review, activation and mobile approval.
tags: [reference, connector, wards, hooks, providers, contract]
updated: 2026-12-19
---
# Karta Connector UX Spec v1

**Status — Implemented within the stated profiles.** The existing connector wire profile remains the baseline. This document records the presentation and management contract for integration connectors. [Connector Spec v1](connector-spec-v1.md) · [Authoring guide](../../development/connector-workers.md) · [UX metadata schema](connector-ux-spec-v1/schema.json) · [Conformance fixtures](connector-ux-spec-v1/fixtures.json)

Normative MUST, SHOULD and MAY use [BCP 14](https://www.rfc-editor.org/info/bcp14/) meanings. The metadata uses JSON Schema Draft 2020-12 and must be validated both structurally and against the reviewed runtime descriptor. Descriptive annotations provide guidance while validation assertions enforce data shape. [JSON Schema validation](https://json-schema.org/draft/2020-12/json-schema-validation). The production API remains defined by `contracts/openapi.yaml`. The production importer and generated API implement the metadata and operator surfaces described below.

## 1. Outcome and boundaries

A user who can install a connector should be able to understand what it does, configure it, associate it with the right agent or lead, understand its permissions and readiness, and find a trustworthy usage example. A developer writing a Python, Node, Go or other compatible worker supplies the same portable metadata and documentation. Karta owns the installed connector workspace and renders it from its own controls and theme. Connectors supply declarative content and capabilities. Runtime messages, provider data and agent instructions cannot change the UI descriptor or operator authority.

The scope covers integration connector management, setup and documentation. Standalone workspace extensions such as a Kanban board and agent-centric plugins will have a future surface contract. In-response generative UI follows its existing component catalog. The connector UX profile introduces no executable UI components, HTML fragments, remote scripts, custom CSS, arbitrary control callbacks, provider credentials in manifests, or browser-issued provider calls. Runtime language, transaction storage engine, transport and worker threading remain independent of the presentation profile.

## 2. Baseline review before UX implementation

The following findings are based on the production OpenAPI and runtime/UI code, rather than the original conceptual examples in the connector design.

| Area | Shipped capability | Gap and consequence | Implementation priority |
| --- | --- | --- | --- |
| Inventory | App label, ID, version if package validated, account enabled state, worker status, routes and grants | No summary, icon vocabulary, explicit readiness reasons or complete declared capability catalog. An enabled registration can still await a worker. Apps with no connection need a setup state. | High |
| Package review | HTTPS Git or ZIP, pinned revision, runtime, entrypoint and fields; optional install activation | Static managed-profile offer differs from actual readiness. Failure is represented as `failed` without a typed activation reason. Technical details dominate review. | High |
| Forms | App/connection scope and five field kinds; required flags; status-only secrets | Missing field guidance, grouping, enum controls, constraints and structured errors. The UI cannot infer provider details or complete a declared webhook step. | High |
| Consent | Synthetic loopback OAuth, scopes and redacted status | Permission purpose labels absent. There is no general provider account creation, real OAuth configuration or callback registration workflow. | High, dependent on backend |
| Agent association | Managed activation selects one ward agent and scope; inventory shows routes and action grants | Separate editing of inbound routes, outbound grants and account identity has no browser mutation contract. Multi-account and team-lead configurations need explicit workflows. | High, dependent on backend |
| Usage | Installed README, active action grants and fallback declared actions | README optional, action details unavailable when an account has neither an activation offer nor grants. Effective authorization and declared capability need to be presented independently. | High |
| Removal | Account disable, disconnect and purge previews with recovery | App-wide resume and launch/uninstall use CLI. Package deletion and version replacement are separately planned. A frontend-only Remove would misrepresent its effect. | High, dependent on lifecycle |
| Mobile | Read-only names/status; desktop-approved activation for one peer/origin for up to eight hours | Mobile summary omits account details and README. Mobile approval does not grant import, configuration or general lifecycle authority. Usage disclosure needs an explicit authorization decision. | Medium |
| Accessibility | Existing shared controls, keyboard-tested import source menu and responsive layout | Connector-specific form errors, status announcements, long metadata, touch target and full cross-theme coverage require explicit acceptance tests. | High |

Evidence: [production OpenAPI](../../../contracts/openapi.yaml), [registration descriptor](../../../daemon/connectorworker/registration.go), [inventory projection](../../../daemon/connectorworker/inventory.go), [installer](../../../daemon/connectorworker/package_import.go), [setup service](../../../daemon/connectorworker/setup.go), [connector workspace](../../../agent-jk/ui/src/features/connectors/Connectors.svelte), [usage guide](../../../agent-jk/ui/src/features/connectors/ConnectorUsage.svelte), [lifecycle view](../../../agent-jk/ui/src/features/connectors/ConnectorLifecycle.svelte), [mobile approval](../../../daemon/server/connector_mobile.go), [browser tests](../../../agent-jk/ui/tests/connectors-settings.spec.ts).

## 3. Developer contract

### 3.1 Manifest compatibility and bounds

`connector.json` stays the root manifest. The existing `id`, `version`, `runtime`, `entrypoint`, `setup`, `event_types` and `job_kinds` retain their meanings. `setup.label` is the canonical visible connector name. The next implementation adds an optional top-level `ux` object validated by [the version 1 schema](connector-ux-spec-v1/schema.json). Missing `ux` identifies a legacy package and preserves existing behavior. Authors of new UX-v1 packages MUST include `README.md` at the package root. A package without metadata or documentation remains importable under the legacy profile.

The UX schema major is independent of `setup.schema_version` and worker protocol version. The reviewed descriptor remains limited to the existing 32 KiB manifest bound, with the existing archive limits. Unknown UX keys, unsupported UX major, duplicate JSON members, explicit nulls, invalid Unicode, broken references and incompatible examples MUST produce a review error before registration or execution. Existing daemons that strictly validate the old manifest cannot accept new `ux` keys until slice UX-1 lands. Version compatibility is resolved at review. Old packages must continue to read, install and run.

### 3.2 Metadata grammar

All metadata strings are plain text. The only rich content is the fixed Markdown README. Human text must contain a non-whitespace character. Semantic validation rejects Unicode control ranges U+0000–U+001F and U+007F–U+009F, except U+000A in descriptions and example prompts. Labels, placeholders and summaries are single-line. The renderer escapes all metadata as text. An author description conveys intent and is never a replacement for Karta’s authoritative effect, operation ID or raw OAuth scope during review and consent. Karta chooses typography, spacing, colors, status styling and all interactions. Icon IDs are Karta-owned, with a generic connector fallback on a client lacking a particular built-in icon. Categories are labels for organization and filtering. Neither represents trust or permissions.

| Key | Shape and constraints | Rendering |
| --- | --- | --- |
| `schema_version` | Integer constant `1` | Compatibility check. |
| `summary` | Required string, 1–240 Unicode characters | One or two concise lines in review and detail. |
| `category` | Optional `communication`, `productivity`, `data`, `activity`, `automation`, `other` | Defaults to `other`. |
| `icon` | Optional `connector`, `mail`, `message`, `calendar`, `document`, `database`, `activity`, `webhook` | Defaults to `connector`. No remote asset resolution. |
| `groups` | Array up to 16, each `{id,label,scope,description?}` | Scope-specific sections in array order. IDs unique across the package. |
| `fields` | Map existing field key to `{description?,placeholder?,group_id?}` | Use existing field label, kind, scope and required flag; annotations only add guidance and grouping. |
| `steps` | Map existing setup step key to `{description}` | Explain the existing step; step type and actual completion belong to the setup service. |
| `actions` | Up to 32 entries `{operation:{name,version},label,description,example?}` | Human action name, purpose and example. Effect, input and result schema, availability and permissions come from the trusted action catalog. `example` contains `prompt` and optional `input` object. |
| `events` | Map declared event type to `{label,description}` | Explain what incoming events do. |
| `scope_purposes` | Map requested OAuth scope ID to plain-language purpose | Explain requested versus granted provider permissions. The raw scope remains available in details. |

Labels and placeholders are at most 120 characters. Descriptions and example prompts are at most 500. Field and step keys use the existing identifier grammar and uniqueness rules. Every annotation MUST refer to an already declared field, step, operation name/version, event or requested OAuth scope. Group scope MUST match the field's existing scope. Duplicate action references and group IDs are invalid. A field can belong to one group only. Fields retain descriptor order within groups, followed by ungrouped fields. Empty groups are omitted in the renderer. Actions retain runtime catalog order, including those without annotations. A missing action description falls back to its operation name and version.

Placeholders may annotate `text`, `url` and `integer` fields. They are forbidden for `boolean` and `secret_reference`. For `secret_reference`, defaults, sample secrets and suggested credential values are forbidden. Instructions can identify where the user obtains a secret. The field's existing write-only semantics apply. An example input, if supplied, MUST satisfy the action's exact pinned input schema and input byte limit with ordinary synthetic values. It is illustrative data. Karta may present or copy it after documentation review, and must never invoke the action or send a chat message merely because an example appears in the package. A read action must retain the existing `read` effect when displayed; metadata cannot reclassify an action or alter a permission.

The existing field kinds (`text`, `url`, `boolean`, `integer`, `secret_reference`) remain the first rendering vocabulary. Choice fields, numerical/unit constraints, field dependencies and default values require additions to the **setup** descriptor and server validation. They are intentionally separate from the annotation schema. UX-3 requires its own versioned setup-validation contract before implementation. Unknown control types must fail review rather than render as a guessed text field.

### 3.3 Example: Echo

An author adds the following optional block to the existing Echo manifest (the full runtime descriptor is [here](../../../scripts/connectors/echo/connector.json)).

```json
{
  "ux": {
    "schema_version": 1,
    "summary": "Returns text unchanged to the calling agent.",
    "category": "automation",
    "icon": "connector",
    "actions": [
      {
        "operation": {"name": "echo.text", "version": 1},
        "label": "Echo text",
        "description": "Return the supplied text in a JSON object.",
        "example": {
          "prompt": "Use Echo to return Hello Karta.",
          "input": {"text": "Hello Karta"}
        }
      }
    ]
  }
}
```

The user sees the friendly action name and description, the actual permission and chosen scope, and an example they can use in the assigned agent's chat. The operation ID remains visible in technical details and in the guide. The author cannot specify the agent, turn on the worker, or create a grant using `ux`.

### 3.4 Example: SMTP and future Strava

An SMTP package can group existing connection-scoped `server` and `password` fields under **Mail server**, explain where to find the server address and application password, then provide instructions for an authorized sending workflow. A send action has an external effect. The current managed read-action launcher cannot start it. A package review for this profile must identify the additional setup or operator-managed launch path and show the declared write effect, pending a supported provider/write profile. No example sends a real email during review.

A future Strava connector uses the same UX metadata to explain app client settings, athlete account consent, and webhook verification. These are separate steps. A successful account link does not prove an event source was registered. An app-level webhook must be shared by its linked accounts according to the provider-specific contract. Real OAuth and event-source registration require their own approved backend profiles. [Existing Strava design](connector-contract.md#strava-setup-example).

## 4. Documentation contract

A UX-v1 package MUST ship a non-empty, non-whitespace UTF-8 `README.md` at the package root, at most 32 KiB (32,768 bytes). The README is included in the pinned review and package integrity calculation. The guide MUST explain:

- What the connector does and its runtime prerequisites.
- How the operator completes required setup without including real secrets.
- Which inbound events, read actions and external-effect actions exist, with prerequisites and provider scopes.
- How to bind a connection to a lead or eligible agent and use it from chat; at least one concrete example for each declared capability class.
- What happens when stopped, disconnected or restarted, and how to recover from setup or activation failure.
- Provider-specific limitations, including any delivery or retry behavior, when relevant.

Documentation is author content. Karta validates existence, non-whitespace UTF-8 and byte size at review. Author conformance review checks accuracy and absence of embedded real secrets. The daemon cannot mechanically prove that arbitrary author prose is accurate or secret-free. Missing legacy README shows the generated guide.

For all new imports, persist an approved source record in the daemon-owned app registration outside the installed package directory. It contains source kind (`git` or `zip`), canonical reviewed revision, canonical HTTPS Git URL for Git, SHA-256 of the exact manifest bytes, and the README SHA-256 when included. Preserve the existing private registration and atomic install rules. The package-local provenance remains a useful audit record, while the registration is the approval anchor. For operator inventory, validate the installed package path and definition identity, verify manifest bytes against the approved hash before projecting `ux`, and verify README bytes before returning documentation. A missing, unreadable or conflicting file cannot change the registered definition or create new authority. Omit changed/unavailable UX metadata and README from the projection, report a guide/integrity status, retain the registered app, and show safe generated metadata and review/reinstall guidance. Legacy registrations without an anchor retain a clearly labeled legacy guide and the current explicit activation disclosure. These checks detect installed-file changes relative to the approved record. Karta's local OS operator is trusted; a process with authority to alter both the daemon-owned registration and package bytes remains inside that trust boundary. The digest check conveys no guarantee that connector code is safe.

Usage guide combines Karta-derived current capabilities/grants and the author README, with those two sources clearly labeled. README Markdown is sanitized with Karta's allowlist, excluding scripts, embedded media, raw forms, executable HTML, dangerous URL schemes and network-fetched images. Links need an explicit user click and safe navigation; render relative package links only when a later bounded local-document resolver supports them. In v1, package README is a single document. Code blocks can be copied. Copy and sample prompts are user actions, and the examples do not perform provider actions. No user setup value, token, real payload or OAuth callback is interpolated into README markup. Do not send package documentation to agents automatically in prompts.

Guide status is deterministic: a verified manifest and matching approved README hash produce `available`; an explicitly absent README on a validated package produces `missing`; a legacy validated package with a readable bounded README produces `legacy`. A missing file when a README hash was recorded, or bytes that differ from that hash, produces `changed`. An unreadable or invalid README produces `unavailable`. If the manifest is unreadable, inconsistent with registration, or has changed relative to its approval anchor, the guide is `unavailable` and metadata is omitted. The integrity projection verifies the manifest and documentation bytes. Managed activation still checks the full installed-file tree under its own authority and launch policy.

UX-1/2 keep the existing bounded `documentation` member of local operator inventory and add `guide_status`. No new guide endpoint is needed for the first increment. Measure inventory cost with multiple packages; a later lazy guide endpoint can be proposed if the measured payload or disk I/O requires it. Ordinary remote clients retain the current app summary scope. A mobile guide projection requires an explicitly approved read boundary; the first UX implementation retains the local guide. Remote activation approval continues to authorize only activation.

## 5. UX behavior and visual contract

### 5.1 Installed workspace

Use Karta's existing workspace navigation, tokens and semantic controls. The screen is an **Operate** surface, with a **Read** usage detail. Desktop presents an installed connector list and selected detail. For each display item, show label, category if useful, optional version, textual state and account count if there are multiple accounts. Icon vocabulary is consistent with Karta. The current selection is distinguishable by text/state and focus, and status does not depend on color alone. Manage and Usage guide are the two durable detail destinations. App and connection selection must be visibly distinct. A single connector with a single connection can select that connection directly, with access to app settings still discoverable.

On narrow screens, primary navigation remains in the normal drawer and the installed list stacks above or navigates into a selected detail without horizontal overflow. Preserve selection and unsaved Manage state while navigating within its guide. If switching to a different target would discard edits or an unresolved operation, show a discard confirmation or preserve a draft keyed to that target. A durable lifecycle operation must be recoverable by its operation receipt on reopen. An interrupted install recovers the observed registration and current state according to section 5.3. Refresh is a read operation and never replays a mutation automatically. Empty state provides import or setup guidance according to client authority, and a failed refresh retains last observed data marked stale rather than presenting an empty inventory.

Primary actions reflect actual daemon authority, not inferred permissions. Desktop local authority permits Git/ZIP review, installation, settings, activation and supported lifecycle operations. A direct local browser can use the existing operator authentication; desktop uses its scoped session. Ordinary remote browser shows a read-only list. Approved mobile browser can start eligible installed workers through its scoped activation endpoint; the request/approval/revoke/expiry states stay visible and the user can compare the code across devices. Mobile import/configuration/removal controls require local operator authority. Do not expose credentials or present disabled fake controls as though some undocumented client can perform a capability.

### 5.2 State model

The UI needs to represent independent state dimensions. The backend is the source of truth for each dimension:

| Dimension | Shipped evidence | UX interpretation |
| --- | --- | --- |
| Registration | `enabled`, `retired`, `app_paused`, current lifecycle policy | Enabled means eligible registration under lifecycle policy. Disabled/paused/disconnected are explicit operator or runtime dispositions. |
| Worker | `listener_off`, `disabled`, `awaiting_announcement`, `manifest_received` | Listener off, stopped, waiting for worker, or manifest received. The last value proves negotiation was observed for the current generation. A new health/heartbeat profile is required before claiming ongoing health. |
| Setup | Field values, required flags, secret `configured`/`missing`, steps | Missing required fields or secrets indicate setup needed. Manual/external steps remain awaiting verification unless the backend provides evidence. |
| Authorization | `unmanaged`, `unlinked`, `linked`, `expired`, `reconnect_required`, `revoked` | Provider account availability, where applicable. A package without an OAuth profile follows its declared external/setup status. |
| Event source | `unmanaged`, `unconfigured` today | Display unconfigured or external management. Webhook registration/verification, polling blocked, and provider subscription state require a future provider-source read model. |
| Capability | Declared catalog, negotiated grant, route eligibility, agent/action grant and actual consent | Declared, configured, available, or blocked, with source of blocker. A negotiated manifest cannot grant access on its own. |
| Operation | Preview revision, durable operation ID, observed result and blockers | Pending, applied, blocked, or unresolved. Unknown provider outcomes remain explicit. |

Derive the list display from server-provided dimensions in this priority order: unavailable/stale observation, disconnected, paused, required setup, stopped/disabled, listener unavailable or waiting for worker, observed worker and eligible capabilities. A mixed-account app displays account counts and a mixed state rather than hiding its disabled or unlinked members under one positive label. App with zero accounts displays **Setup required**. An available read action can coexist with disabled inbound events. State labels must avoid conflating provider linkage, registration, and worker readiness. For the current read-only remote summary, display its exact registration status only; richer summaries need contract and disclosure review.

### 5.3 Review, add, configure and enable

| Step | User-facing interaction and validation | Failure or recovery |
| --- | --- | --- |
| Choose source | Add connector → Git repository or local ZIP file. Show source rules inline and keep entered source until canceled. | Invalid URL, size/path/manifest errors get specific safe messages and a recovery action; no installation or execution. |
| Review | Present name, summary, capabilities and external effects, setup requirements, source, pinned revision, runtime and version. Technical source digest, entrypoint and limits are expandable details. Show declared read and write effects from authoritative descriptors and relevant permissions. | Failed review never registers or launches; expired review requires re-review. Unknown metadata paths and broken refs explain the affected field. |
| Install approval | Default **Enable after installation** checked iff daemon offers supported managed activation and the operator can choose an eligible ward agent and scope. One eligible agent can be preselected visibly; multiple require explicit selection. Default scope `local` only for current managed profile, visible and editable. Unchecking installs without activation. No eligible agent offers create/select later or install stopped. Setup-dependent or unsupported profiles use **Install connector** and explain prerequisites. | Review must never execute connector code. Install pins exact approved bytes. While the review is retained, a lost receipt is recovered by repeating the exact approval. Review IDs are in memory and expire after ten minutes or can be evicted. If the review has expired, was evicted or the daemon restarted, refresh inventory and compare the approved connector ID and canonical source kind/revision (and Git URL for Git) with its daemon-owned registration anchor. A matching installed package means registration committed; display observed current worker state rather than inventing the historical activation outcome. A missing package permits a fresh review and explicit approval. An existing package with unknown or different provenance requires operator investigation. Never automatically run activation again after lost review evidence. |
| Installation and activation | One confirmation commits reviewed registration, then starts only the requested supported worker. Show progress for installation and startup. Report **Installed and enabled** only after successful manifest negotiation. | Failed activation leaves the approved installation available, returns a stable safe reason, and provides retry or complete setup. A retained replay receipt is historical; refresh current inventory before showing readiness. If the browser lost the pending ID (for example after a tab closes), reopening the workspace can show the installed/current state, while historical success remains unknown unless a retained response is available. |
| Configure | Present app-wide fields once, then connection-scoped fields for the selected account. Labels, description, required markers and grouped sections are declarative. Karta handles revision, field validation and secrets. | Wrong value identifies the field; a stale revision keeps edits available for reconciliation. Network failure preserves draft. Secrets remain write-only and are not retained in drafts. |
| Link account | OAuth action appears only when backed by the supported daemon profile. Present requested scope purposes before consent, then actual granted scopes and relevant capability restrictions after consent. | Denied/expired/wrong-account callbacks preserve existing valid links; reopen can recover pending operation. Provider credentials never reach the browser. See [RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html) for applicable code-flow, state binding and PKCE security requirements. |
| Event source | Explain webhook, polling or external setup only when declared and supported. Expose registration, verification, source status and ownership independently from account link. | Manual/external step remains pending or externally managed; missing callback/reachability, failed challenge or shared subscription conflicts need explicit recovery. |
| Use | Usage guide presents the actual assigned agent, granted operations, scope, declared capabilities lacking authority, documentation and copyable sample prompt. | Example does not execute by itself. An agent call must still pass existing grant, schema and effect policy. |

The host validates all mutations. Network, provider, and process errors have safe stable codes and human recovery guidance. The form may perform matching prevalidation for usability. It must not silently normalize opaque provider identifiers, accept unsupported field kinds or overwrite a sibling connection or app configuration. Secrets entered into a password field are cleared after the request completes or when authority is lost. Keep, replace and clear are distinct operations. No auto-refresh may overwrite unsaved normal fields. Managed workers stop at shutdown and revoke their generation. The separately approved [connector resume policy](connector-resume-policy.md) supports persistent automatic startup of an exact managed approval.

### 5.4 Associate agents and teams

Expose association in terms users understand. **Incoming events** choose one eligible entry agent (a team lead where delegation is configured), event type, precise allowed source keys, session policy and reply permission. **Agent actions** choose an eligible caller, connection, declared operation version and resource scope. These are distinct grants. No package field may name an agent or silently extend access to another agent. The lead may delegate according to existing Karta policy; companions require their own action grants. Present effective route/grant state and who has access. Removing a grant or changing its target must use a revision-aware operator API, with existing durable work and cutoff policy respected. The current UI can display routes and grants and can choose a read-action agent on managed startup. Editing routes, granting per action and adding provider accounts require UX-4 and supporting operator APIs.

### 5.5 Disable, disconnect, removal and maintenance

The detail view presents supported lifecycle operations with clear effect descriptions. Disable blocks new work and may drain begun work; disconnect revokes one account binding; remove app detaches its account registrations with the defined lifecycle scope; uninstall unregisters a launch with the existing semantics; purge removes eligible settled runtime state only after preview. The operator reviews affected accounts, queued/begun/unknown work, cleanup actions and blockers before any destructive confirmation. Current app/package data retention and worker cleanup follow the lifecycle contract. Do not imply package files have been deleted until a package deletion operation is implemented and verified. No operation silently resends an ambiguous external effect. Same-account reconnect and rollback need explicit version/source and authority checks. Reopen operation by durable ID, reject stale previews, and present new preview rather than applying old scope. A derived status badge is never a substitute for the real operator action.

### 5.6 Accessibility and responsiveness

Use label associations, keyboard-operable source menu/selection/dialogs, meaningful aria-current or pressed state, textual status, focus return and visible focus. Validation errors associate with the affected control, and async install, connect, activation and lifecycle states announce concise progress/results without repeatedly stealing focus. Support Karta themes, high contrast, narrow viewport at 320 CSS px, zoom to 200%, long connector names and localized text lengths. Ensure keyboard order and touch affordance. Meet WCAG 2.2 AA applicable criteria including reflow, keyboard, focus visibility, labels/instructions, error identification and status messages. Minimum pointer targets follow criterion 2.5.8; aim for 44 CSS px touch controls, a Karta design target exceeding the minimum. [WCAG 2.2](https://www.w3.org/TR/WCAG22/) · [Target Size (Minimum)](https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum).

## 6. Contract and implementation surfaces

Proposed wire changes are additive within the existing management API. The actual OpenAPI changes and generated bindings belong in each slice. Package metadata schema is subordinate to the runtime descriptor and operator authority.

| Surface | Existing boundary | Required change |
| --- | --- | --- |
| Manifest parser and validation | `daemon/connectorworker/package_import.go`, `registration.go` | Parse optional `ux`, validate its closed schema and cross-references, validate fixed README and bounds, retain provenance. No worker execution or network lookup during metadata validation. |
| Package review | `POST /api/admin/connectors/packages/review` and `/packages/review-zip` | Optional `ux` projection, declared capability summaries including authoritative effect, documentation availability, and eligible activation offer or reason. Eligibility may change before install and must be rechecked. |
| Install approval and result | `PUT /api/admin/connectors/packages/{review_id}` | Existing optional activation intent committed once and result retained. Add optional typed `activation_error_code` for failed startup; display safe mapped recovery. Bind replay to commit and activation fields. |
| Local inventory and guide | `GET /api/admin/connectors` | Optional validated `ux`, declared capability catalog, approved source record, integrity and guide status, and bounded README in local operator inventory. Add redacted readiness projection. Separate registration, worker, account and source state. |
| Setup | Existing setup read/write, secret and OAuth routes | Return field/step annotations (keyed to current descriptor revision), structured safe field errors, and, in UX-3, constrained choice/range metadata and server validation. Authorization and event-source capabilities remain authoritative. |
| Associations | Existing inventory routes and grants; runtime admission uses registered policy | UX-4 adds revision-checked operator endpoints for account creation, route/grant preview/apply and reference validation. Exact endpoint contracts require dedicated change; no direct UI write to registration files. |
| Mobile | `/api/connectors` and `/api/connectors/mobile-access` | Preserve current authority and narrow projections. Every additional remote read or write requires an explicit scoped contract and disclosure review. |
| Lifecycle | Existing preview/apply/operation endpoints | UX-5 exposes app and launch operations whose contracts already exist and designs package deletion/upgrade separately. Use durable operation status. |

### 6.1 Required additive data shapes for UX-1 and UX-2

These shapes are draft production-contract requirements. All newly added response members are optional for compatibility with older clients; clients must treat absent readiness or integrity members as unknown and preserve their legacy fallback. The new daemon emits the following fields when the relevant source exists. Reuse the existing generated `ConnectorWorkerActionVersion`, event type and job kind definitions.

| Existing response | New fields | Rules |
| --- | --- | --- |
| `ConnectorPackageReview` | `ux?` (the validated object), `declared_actions` (array of `{operation,effect,input_bytes,result_bytes}`), `readme_included` (boolean), `activation_unavailable_reason?` (enum), `activation_error_code?` (enum on returned failed install) | Existing `event_types`, `job_kinds`, `fields`, `activation`, `activation_result`, source and version retain meaning. Project the pinned review. When an activation offer exists, omit unavailable reason. Show declared effects and operation IDs independently of author descriptions. |
| `ConnectorInventoryApp` | `ux?`, `approved_source?` (`{kind,revision,git_url?}`), `source_integrity` (`verified`, `legacy`, `changed`, `unavailable`), `guide_status` (`available`, `legacy`, `missing`, `changed`, `unavailable`), `catalog?` (`{source,actions,event_types,job_kinds}`), `configuration_status` (enum below) | Approved source is the daemon registration anchor, not package-provided provenance. Git form requires canonical `git_url`; ZIP form omits it. `source_integrity` refers to the approved manifest, not a complete installed tree scan. `guide_status` is separately checked. `documentation` appears only with `available`/`legacy`. `ux` appears only with verified manifest. Catalog `source` is `reviewed_package` or `registration`; for registration-only entries, actions come from the trusted definition and event/job lists are configured capability unions across the app's accounts, so the UI labels them as configured. Omit catalog if authoritative information is unavailable. |
| `ConnectorInventoryConnection` | `configuration_status`, `authorization?` (existing setup authorization enum), `event_source?` (existing setup event source enum) | Derive against current registration and existing setup ledger with a bounded read. Missing required app fields and missing required connection fields remain separately visible. Never include settings values, secret refs, provider account identifiers or callback material in this readiness summary. |
| `ConnectorInventoryActionGrant` / `ConnectorInventoryRoute` | `availability_status?` (`configured`, `eligible`, `blocked`, `unknown`), `unavailable_reason?` (see below) | For action grants, preserve existing `effective`. An effective action grant plus observed current manifest and current lifecycle enables the label **Eligible**; actual call authorization still depends on actor, scope and execution. A configured route can be labeled eligible only when current connection authority, enabled route and negotiated event capability agree; source readiness is separate and each event still requires exact route match. Do not infer heartbeat, external connectivity, actual provider delivery or execution success. |
| `ConnectorSetupView` | `setup_presentation?` (`{groups,fields,steps,scope_purposes}` using scope-relevant annotations and current revision) | Do not expose annotations for unknown fields; if no valid metadata, retain descriptor labels and default rendering. No settings/secret values in `ux`. A step with a different scope remains visible only where its own scope applies. |

`configuration_status` is `not_required` when no required fields exist in that scope, `complete` when every required ordinary field passes the existing setup validator and every required secret has a stored reference, `incomplete` when a required field or reference is missing/invalid, and `unknown` when the setup state cannot be read or assessed. A stored secret reference conveys configured state, not proof that the keyring or provider will accept it. Manual steps and account/source states remain separate, so `complete` never means all onboarding is complete. The projection uses one bounded ledger summary operation over relevant app/connection keys (storage implementation remains engine-independent). Avoid client N+1 reads, per-connection provider calls and keyring value reads. A partial ledger failure yields `unknown` for affected scopes, retaining the rest of the inventory.

Availability reasons are stable, nonsecret codes: `connection_disabled`, `connection_retired`, `app_paused`, `listener_off`, `worker_unannounced`, `capability_unnegotiated`, `authorization_required`, `scope_not_granted`, `route_disabled`, `unknown`. Use only a reason established by the corresponding policy check and relative to the observed grant/route. `configured` denotes a recorded grant or route awaiting confirmation; `blocked` denotes a known current refusal. If unavailable evidence prevents assessment, use `unknown`. Required-field completeness is a setup signal; it does not add an admission check to externally managed workers that current authority already permits. The local UI explains actual blockers without silently fencing runtime work. Declared actions lacking a grant are listed as declared with no current agent grant.

For each connection, list-state precedence is: unavailable or stale observation → retired → app paused → incomplete required app or connection configuration / required authorization missing → disabled → listener off → awaiting current manifest → observed manifest with current authorization/grant status. Show the registration state alongside any setup prerequisite. For app-level display, zero accounts means setup required; one account inherits its derived state; multiple accounts with identical state share that label and count, otherwise **Mixed** with counts by state (including unknown/stale). A ready label must be limited to the observed capability; a `manifest_received` worker is displayed as announced, with source and provider status separately. The remote summary remains its existing `enabled` registration Boolean.

`activation_unavailable_reason` values and precedence for review are: `setup_required` (fields, steps or authorization profile outside the supported direct-launch profile), `operator_managed` (other unsupported capability/runtime profile), `platform_unsupported`, `listener_unavailable`, `runtime_unavailable` (declared command unavailable). Review checks the known prerequisites without running a package or dependency installer. Agent eligibility is resolved in the install form and revalidated by the daemon at confirmation. A launch can still fail despite a valid review. For an explicitly requested activation that failed after install, `activation_error_code` is one of `connector_integrity_failed`, `connector_activation_blocked`, `connector_activation_failed`, `invalid_request`, `unavailable`; map the daemon's existing activation refusals to these safe codes. An unknown failure uses `unavailable`. The receipt contains no raw process stderr or secrets.

Review errors for the new block use the existing safe error response and a proposed optional `path` JSON Pointer naming the affected manifest member (for example `/ux/fields/client_id/group_id`). Error codes: `connector_ux_invalid` for structural/semantic metadata errors, `connector_ux_unsupported` for unsupported major, `connector_guide_required` for absent README in UX-v1, and `connector_guide_invalid` for unsafe/invalid README or bound violations. `path` is `/README.md` for package file validation. A pointer uses known member names, validated identifier keys or array indices; for an invalid unknown key use its parent pointer. Never include the offending raw value, process output, credential, or arbitrary author-controlled error markup. Multiple errors may be returned in deterministic manifest traversal order in a future extension; the first error is sufficient for UX-1. Existing non-UX review errors retain their semantics.

### 6.2 UX-3–6 are implementation scopes

UX-1/2 are build-ready contracts subject to review approval. The later slices define outcomes and boundaries. They require separate contract approval before implementation. In particular, UX-3 must choose explicit per-kind constraint rules (typed enum values and display labels, length/range limits, safe integer bounds and field-level error pointers), prove server-side validation matches UI and CLI, and decide how to handle changed constraints on old values. UX-4 needs revisioned account and route/grant operations with concurrent edits and cutoff semantics. UX-5 needs a separate package/version/source lifecycle design and provider-specific verification. UX-6 must settle any new remote data projection before exposure. None is authorized by the visual descriptor alone.

The browser imports only generated response types from the existing API client and renders safe data. The daemon owns validation, storage, consent and runtime operations. The package's protocol remains language and transport agnostic. The UI never reads installed files directly. No new storage engine or per-connector frontend runtime is required.

## 7. Sequenced implementation plan

| Slice | Scope and dependency | Done when |
| --- | --- | --- |
| UX-1 — Metadata and author validation | Add optional `ux` profile validation, semantic references, README requirement for opt-in packages, provenance hashes, review projection and compatibility fixtures. Independent of UI rendering. | Legacy Echo still installs; opt-in Echo reviews; bad schema/version/ref/README examples produce deterministic review errors; no execution during review. Two validators agree on structural cases. |
| UX-2 — Presentation and usage | Depends on UX-1. Render summary, built-in icon, category, account states, declare/effective capability details, field/step descriptions and README in current workspace. Improve review hierarchy, activation outcome explanation and accessible UI states. Implement sanitized guide integrity read. | Echo receives a usable end-to-end guide, install-and-enable default is visible, failure/retry clear, long strings/mobile layout usable, legacy fallback works, no unauthorized metadata on remote projections. |
| UX-3 — Setup validation and progress | Depends on UX-1. Extend setup contract with bounded constraints, enum choices, per-field safe errors and revision-aware drafts. Reuse current field kinds first; additional controls only with matching server validation. Make known OAuth step status actionable. | Invalid choice/range fails identically via CLI/API/UI; required/missing secrets are distinct; stale saves preserve nonsecret draft; rejected auth or interrupted setup resumes safely. |
| UX-4 — Account/agent association | Depends on UX-3 and existing lifecycle/admission authority. Design explicit account registration and revisioned route/grant operations, then render forms. Real provider profiles require separate consent/egress policy and supported worker handoff first. | Multiple connections under one app remain independent; no ambiguous route can be enabled by accident; caller/lead/scope distinction is visible; unauthorized action/route changes fail on server. |
| UX-5 — Maintenance and source lifecycle | Depends on UX-4 where account/source mutations are involved. Complete supported disable, reconnect, app and launch UX, and separately design versioning, actual package deletion and provider source observability/recovery (webhook/polling). | Shared app sibling remains active; stale preview blocked; unknown external outcome preserved; reported removal reflects actual retained files; upgrades/rollback only after explicit approval. |
| UX-6 — Release and mobile capability review | Depends on UX-2 for basic UI; UX-3–5 for full provider management. Run end-to-end author and operator journeys, accessibility and responsive checks, and evaluate separately authorized mobile guide/source and management scopes. | Native WebKit, browser and conformance tests pass on relevant flows; remote credentials/callbacks/configuration cannot leak; support and documentation matrix published. |

UX-1 and UX-2 should start first. UX-1 includes the approved-source anchor and typed review errors; UX-2 includes the redacted inventory projection and current-state/recovery UX. They establish a stable developer-facing metadata/documentation contract using the installed connector model and the existing runtime, without waiting for provider setup, account creation or webhook management. UX-3 can follow independently of provider-specific OAuth support. Full provider onboarding depends on earlier connector runtime slices and live-provider approval. Future standalone workspace UI plugins need a separate contract and are intentionally out of this milestone.

## 8. Acceptance test matrix

The [fixtures](connector-ux-spec-v1/fixtures.json) include executable structural cases and named semantic scenarios. Semantic scenarios are acceptance requirements. Production importer, worker and UI tests exercise the supported profiles. Cross-reference and package integrity cases must be exercised against the real reviewed manifest and installed files; a JSON Schema validator alone cannot prove them. The following UI/operator acceptance cases gate implementation by slice.

| Case | Expected behavior |
| --- | --- |
| Modern Echo, valid README, one eligible agent | Review metadata and code execution consent; default enable selected; install and confirm manifest; real Echo action works from assigned agent; guide shows exact action and example. |
| Multiple eligible agents or no agent | Require input when ambiguous; allow installation stopped; no grant inferred from name, route or package metadata. |
| Install failure after registration, lost response, repeat approval | Retain package and stable outcome; review receipt is idempotent; retry activation explicitly; refresh shows actual state. |
| Same package, modified archive or README, expired review | Only reviewed bytes install; integrity failure blocks activation; changed guide is not presented as approved documentation. |
| Legacy package without `ux` or README, invalid new metadata, future version | Legacy remains usable and fallback guide appears; invalid metadata and unsupported version fail review before execution. |
| App-only OAuth import or multiple accounts | No premature Enabled claim; app fields shared, account fields isolated; identity binding explicit. Partial consent affects only corresponding capabilities. |
| Required config, secret replacement, stale revision | Field-associated validation; configured secret value never returned; do not clear unchanged secret; losing authority clears secret input; stale ordinary draft remains recoverable. |
| Worker listener off, manifest absent, linked account but webhook unconfigured | Show each independent dimension. No status represents a provider signal that has not been observed. |
| Route collision, removed agent, lead delegates, ungranted read/write | Refuse ambiguous or invalid route; no implicit reassignment or grant propagation; action retains server authority. |
| Disable, disconnect, stale preview, two accounts, unresolved job | Explain precise scope and effect; preserve sibling and unresolved outcome; no surprise provider retry. |
| Mobile ordinary, pending, approved, revoked, expired | Show read-only registration status, compare approval code, expose scoped Enable only with approval, refresh after revocation/expiry; protected API refuses unauthorized changes. |
| Malicious descriptor/README | No script, remote icon/image, arbitrary markup, command execution, automatic external navigation, secret disclosure or new authority. |
| UI resilience | Desktop 1440 px and 1024 px, narrow 390 px and 320 px, 200% zoom, dark/light/high-contrast, keyboard and touch. Error/status screen-reader behavior and focus restoration are verified. |

Verification uses the existing Go registration/worker/runtime tests, generated API conformance against actual daemon/product, Playwright connector browser suite, WebKit desktop fixture and appropriate accessibility/manual checks. Include author fixtures implementing a Python read-action connector, a configured messaging example, and a provider setup descriptor with unimplemented steps explicitly identified. The existing worker language conformance remains independent.

## 9. Implemented operator profile

- **UX-1 and UX-2:** Reviewed metadata, README and package tree checksums are stored in daemon-owned registration. Installed inventory distinguishes declared capabilities, grants, readiness, documentation integrity and activation blockers.
- **UX-3:** App and account configuration forms use typed validation, grouping, hints and explicit consent purposes. The server returns safe field paths for invalid input. Secrets remain write-only. A newly registered synthetic OAuth account may link while stopped before any enabled generation; a recorded cutoff prevents that exception. Changing its generation invalidates an old consent stamp.
- **UX-4:** The operator can register a disabled account attached to an existing launch and pin its expected provider identity. Route and action edits require a stopped, drained account, the current revision and explicit preview approval. Overlapping inbound routes and undeclared capabilities are rejected. Grants are scoped to a selected agent. The external worker still requires its existing approved launcher and generation credential.
- **UX-5:** App and launch lifecycle operations use existing durable previews. Package replacement uses a separately reviewed Git or ZIP revision, requires a stopped and drained single-connection local read-action package with compatible setup/action definitions, and rotates its generation. Up to sixteen checksum-anchored prior copies can be reviewed for rollback or explicitly removed when inactive. Legacy copies without a tree anchor remain outside rollback history. Source readiness remains based on observed evidence. General provider webhook registration, live OAuth and arbitrary worker launch profiles require their own provider/runtime implementation.
- **UX-6:** Mobile inventory remains read-only and redacted for ordinary browsers. Existing desktop-approved activation remains available on mobile. Configuration, source review, version changes and lifecycle mutations require loopback operator access.


### Workspace refinements and execution recovery

Single-connection entries use a compact installed row with the package icon, label and effective status. Manage, App settings and Usage guide use the shared workspace tab treatment. Multi-account apps retain individual account selection. Pending mobile approvals appear contextually in Connectors on the host, with explicit matching-code approval and revocation. The header has no permanent mobile approval button.

Agent runs discover eligible actions through `karta connector list` and can invoke them with `karta connector call` directly or via their Bash bridge. Automatic startup is a durable local approval for the supported Linux read-action runtime. The [resume policy](connector-resume-policy.md) describes identity, process ownership, fresh generations, explicit disable and bounded recovery.
