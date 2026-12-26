# Botworks product context

Botworks lets people configure local agents, hand them work, and inspect the result and its history.

## Who it serves

First-time AI chat users, developers and power users who want a desktop or browser workspace with direct
ownership of their configuration and local data. There is no Botworks account or
shared cloud workspace. A model provider is configured separately and may be
local or remote; local ownership is not the same as air-gapped operation.

## What people do

| Surface | Workflow |
| --- | --- |
| First run | Connect a chat model, name a personal assistant, optionally provide a preferred name, role, interests and working preferences, and select from 42 bundled productivity workflows (35 recommended). The daemon keeps resumable setup progress under `~/.zbot/ui/onboarding.json`. The first task opens the actual assistant chat. Existing installations can open setup in Settings. Skill installation works offline; workflows requiring local tools identify those dependencies. |
| Workspace | The Botworks icon opens window modes and appearance restoration. Workbench shows the conversation index and Outputs or Log inspector. Focus shows the current conversation and composer. Pocket accepts a prompt in a compact window. Monitor presents the current execution status and available progress. The desktop uses frameless native controls while the browser uses in-page layouts. Narrow windows and phones use one full-width surface at a time, with navigation and Outputs or Log opening as full-screen panels. The composer remains at the bottom and the draft survives navigation and panel changes. |
| Read aloud | Play saved assistant responses using a local speech profile. Pause, resume or stop the inline player. Settings → Speech manages installed engine/model versions, voices, previews and default selection. A new default applies to future playback while the active job keeps its original profile. |
| Artifacts | Agents explicitly publish generated files using the artifact command. The local library and conversation Outputs expose committed artifacts, direct download links and immutable versions. Artifact viewer links open in their own browser tab or native desktop webview with compact Botworks controls. Settings → Artifacts controls publication and viewing without deleting stored files. Markdown opens as a styled, theme-aware document with a source view and original download. Safe basic previews and generic downloads remain available. Rich previews show revision-scoped visual cards in the library and conversation Outputs, including rendered Markdown/CSV excerpts, isolated HTML/SVG, raster images and first-page PDF/Office thumbnails. Guest Markdown uses a server-rendered document with embedded resources blocked. Optional local Office PDF conversion, isolated interactive HTML and expiring, revocable guest links are independently controlled. Guest sharing requires operator configuration and excludes local-only sources. |
| Quick Chat | Ask a question and see the answer stream with the model selected in the bottom composer. First use includes example prompts and guided model connection when no catalog models are available. The searchable model picker groups chat models by provider and shows current and recent selections. Typing `$` lists eligible ward agents and described subagents. Choosing a subagent in Quick Chat opens a ward-agent chooser and prepares a delegation draft; an existing ward conversation prepares the draft within its allowed delegation scope. Typing `/` lists installed skills and inserts a skill instruction when selected. |
| Chats | Use New chat to choose general chat or an agent, or hover over an agent row and click its plus to open a fresh chat directly. The plus also appears on keyboard focus and stays visible on touch. Select the agent row to expand or collapse its chat history. |
| Agents Hub | Open the agent directory, select an overview, launch a chat or configure an agent. Create an agent through Purpose, Workspace and Review, with detailed authoring available, or start creation from a completed Quick Chat task. Agent settings holds the name, purpose, memory, and Generative UI. Instructions holds the authored sections and a read-only compiled prompt. Each agent is assigned to a ward and can become its default. Launching an agent starts a separate chat. Definitions without an explicit type are companions, available for delegation and hidden from the directory and new-chat choices. |
| Research and Work | Start goal-driven work, inspect plans, progress, tool calls and delegated work, and steer or stop a live run. The Timeline persists with the conversation. |
| Wards | Organize user-owned knowledge in a local vault outside the daemon home. A ward can host sessions. Deleting a ward requires confirmation and removes the ward and its sessions. |
| Memory | Browse and search Alaya’s local memory records and knowledge graph. The browser view is read-only. Agents share the service, with recall and writes subject to runtime policy. |
| Schedules | Configure recurring goal runs, including from completed agent work. The goal, agent and model can be reviewed, and the daemon previews the next run using its scheduled time and timezone. Each schedule keeps its own conversation, with at most one run in flight. |
| Skills and MCP | Manage local skills and configure or test MCP servers. Settings → Skills enables the read-only OS-user `~/.agents/skills` source, with shared source labels in the library and slash suggestions. Managed and active ward skills take precedence. Preview a skill import before installing it. The active run exposes available capabilities through `karta help`. |
| Providers | Browse searchable provider cards with credential readiness and cached chat-model counts. Open a read-only details dialog to test a connection and inspect model limits and their sources, or edit a managed provider in a focused dialog with advanced settings, explicit discard confirmation and a full-height layout on narrow screens. Cached models are searchable without connecting to the provider. Daemon-managed credentials live in the OS keyring. Refreshing public model metadata requires an explicit action. |
| Shell preferences | The daemon stores layout and appearance choices. Clients read and update them through the preferences API. |

The composer remains at the bottom of the conversation and includes the model picker beside the submission controls. The model picker offers verified conversation models, a separately labeled Unverified group, provider and model search, and three recent choices stored in daemon preferences. Model selection applies to the active conversation, and the context meter beside it opens an animated context window with estimated input usage, input budget and reclaimed context. The conversation workspace provides a global search palette (Ctrl/Cmd+K), working and attention shortcuts, and daemon-persisted pinned conversations. The inspector defaults to Outputs, followed by Log. Log holds the execution timeline and agent activity. Outputs groups saved result cards, conversation uploads, verified deliverable paths and cited links. Result cards can open in a larger preview, copy their data, export a table as CSV or a composite card as JSON, and explicitly save stored card JSON to the bound ward's outputs directory. The ward writer refuses overwrites, and saving waits until workspace mutation is available. Text and raster uploads have bounded previews; other files can be downloaded. The composer shows live plan progress and pending steering. An eligible queued text instruction can be withdrawn before dispatch, or saved as a draft and submitted after the exact live run stops. Draft revisions are stored in the local conversation database and conflicting edits remain visible for resolution. The Agents Hub overview shows its active chats, recent results, configured capabilities, attention items and scheduled work. Capability rows open the related configuration or skills, connector and memory destinations, with an explicit return to the agent.

The embedded browser UI and Wails window expose the same app. When the
primary navigation has its own rail, a rounded workspace frame groups Chats,
the conversation, and the docked Work or Context pane. Narrow layouts use
drawers. The `zbot` CLI
uses the same generated daemon contract. A headless daemon can run without a
ward vault. Skill and hook files are local, user-owned configuration.

Trusted operators can reach the loopback daemon through OpenSSH. External programs can launch `zbot stdio` to submit text goals, observe session events, and recover accepted work using a submission ID after a disconnect. [CLI access guide](../development/cli.md#programmatic-stdio)

An operator can enable a dedicated loopback listener for trusted synthetic connector workers. Each worker uses a connection-scoped credential to discover its identity, negotiate capabilities, and submit normalized events. Botworks saves accepted events and starts the configured lead in an isolated research session. The run appears in the ordinary Timeline, and the original worker can recover its receipt after restart. A granted synthetic route can deliver one final reply to its original thread. Workers recover uncertain sends through provider evidence. Operators can preview and apply connector cutoffs, bound the drain of begun replies, and purge settled connector state through the loopback operator API and CLI. The same surface exposes connector setup descriptors, write-only keyring credentials, and synthetic OAuth account linking. The Telegram simulator proves that an allowlisted message can reach its configured lead and receive a reply to its original message. A live Telegram trial requires approval of the data path and a procedure for unresolved sends. A run can use the scoped action bridge to invoke a permitted simulated read for a specific account and resource. Action grants apply independently of inbound routes and same-origin replies. Connectors has a main sidebar destination for Git and local ZIP imports, descriptor-driven setup, worker and account status, and lifecycle previews. A single-connection connector appears as one installed row with its name, icon and effective status. App settings and the usage guide remain accessible through detail tabs. A desktop operator can review an HTTPS Git URL or selected local ZIP and add connector setup pinned to the reviewed commit or ZIP digest. Desktop users can install and enable an eligible trusted local read-action package in one confirmation, selecting a ward agent and scope. Enable is selected by default for supported packages. A failed start leaves the installed connector available for retry. Packages requiring configuration or an operator-managed launcher retain their setup steps. The connector detail includes a reviewed README.md usage guide, declarative capability metadata, setup validation, readiness reasons, account and agent association, and scoped app and launch lifecycle controls. Compatible stopped read-action packages support reviewed replacement, rollback and inactive-version removal. Managed workers revoke their credentials at exit or shutdown. On supported hosts, a desktop-approved automatic startup preference preserves the user’s enabled intent and exact agent/scope and package binding across restarts. Explicit Disable persists across restarts. Worker readiness and bounded recovery are separately visible. Remote browser clients can view registered connector names and enabled status using the ordinary daemon access policy. A remote browser can request mobile activation access, which a local operator approves by matching the request code in the contextual panel on the Connectors workspace. Approved browsers can enable eligible installed connectors for eight hours or until daemon restart, with revocation from the host. Import, configuration and lifecycle management retain the loopback operator boundary. [Local connector worker guide](../development/connector-workers.md)

Create and Configure edit the same instruction fragments. The wizard offers
optional model drafts, and both flows show the authored block compiled by the
daemon. Identity and Soul Markdown imports become text under
`operating_instructions` in the agent YAML. A prompt edit converts existing
Soul-file references to inline text. Ward rules and `MEMORY.md` are shared.
Alaya is optional, and guided setup starts with Generative UI enabled. Root research agents can stage native result cards with a direct publication command or an explicit publication command in their guarded shell step. Saved cards replay on desktop and mobile.

A five-color ray circles the composer while the visible chat's new run is
working or streaming a reply. Pause the animation from the composer to show
the static outline while work continues. Reopening an active conversation or
using Reduced Motion or High Contrast shows the static outline from the
start.

Quick Chat and research share the engine's command tool. The model receives
the detected `bash` and/or `powershell` tools and discovers the capabilities available to the run through
the `karta` bridge. Hooks can govern run actions. Tool calls, hook decisions,
delegations and compactions appear on the Timeline. See
[Hooks](../development/hooks.md) and the [CLI guide](../development/cli.md).

## Product boundaries

- No hosted workspaces, shared accounts, or multi-tenant security model.
- No inference-provider lock-in; no user-selectable agent-engine switch.
- Work should be visible and controllable, not described as guaranteed or
  completely isolated. See [Security](../../SECURITY.md) for the trust boundary.

[Architecture](../../ARCHITECTURE.md) explains ownership and state. The
[product-spec index](index.md) links to the contracts and conformance checks.

### Model reasoning effort

The composer model picker shows the selected model's verified reasoning controls.
Default inherits the provider setting (or the pinned agent's policy when no
conversation override has been made). Named levels include Low whenever the
provider supports it. Models with binary thinking controls show On and Off.
The daemon validates the requested level against the selected provider/model and
applies its protocol mapping for every call in the exchange. Preferences are
remembered per conversation and model in the daemon-owned shell layout.
Agent model pins may also carry a default effort. A conversation choice takes
precedence for that model, including an explicit return to provider defaults.
Ollama discovery reads the existing native model metadata during model refresh.

### Composer actions

The composer uses a stable primary action slot. A verified idle conversation
shows Send. A running, cancellable attempt shows Stop, and an actionable
draft reveals Send update beside it. The update is bound to the confirmed
run attempt. A stale attempt keeps the draft for explicit resubmission.
While the run's status is unverified or the session still holds a live admission lease without a cancellable attempt, the composer waits for confirmed idle state.
The Working disclosure contains per-run animation pause and resume.
Appearance includes a persistent composer animation preference. System
reduced motion and High Contrast use the static working outline.
