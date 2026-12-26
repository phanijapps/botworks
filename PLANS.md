# Plans

Current behavior lives in the [product documentation](docs/product-specs/index.md).
Use this page for proposed work and unresolved decisions that span packages.

- **Cross-platform shell routing.** Implemented startup detection and tool routing for Bash and PowerShell, including WSL routing and per-run script bridges. Native Windows PowerShell tests passed; native WSL validation remains open. [Minimal implementation](docs/design-docs/cross-platform-shell-proposal.md).

- **Go-style distribution.** Separate future slice for a versioned, command-line install and launch experience across platforms. Investigate an independently installable Go launcher and prerequisite/artifact provisioning without coupling distribution to the shell runtime. [Distribution scope](docs/design-docs/cross-platform-shell-proposal.md#separate-distribution-slice).

- **Windows code signing.** MIT licensing and [SignPath Foundation enrollment plan](docs/design-docs/windows-code-signing.md). Approval and signing credentials are pending.

- **Desktop installers.** Windows native release builds, a double-clickable setup executable with silent installation, checksum-verified PowerShell installation from a GitHub repository URL, and macOS source installation. Both use pinned native runtime provisioning and per-user app packaging. See [installation](README.md#install-the-desktop-app).

- **Shared Agent Skills.** Implemented optional discovery of the OS user's read-only `~/.agents/skills` library through the existing registry, run skill index, composer and onboarding. [Design and sequential slices](docs/design-docs/shared-agent-skills-proposal.md).

- **First-run assistant setup.** Implemented provider-first onboarding, optional personal preferences, a curated offline starter skill pack and a real first task. [Design and sequential slices](docs/design-docs/first-run-setup-proposal.md).

- **ChatGPT plan provider.** Proposed account-backed model connection using official Sign in with ChatGPT, keyring-backed credential renewal and shared Responses transport for Quick Chat and Eino ward runs. [Architecture](docs/design-docs/chatgpt-plan-provider-proposal.md) · [Provider card design and atomic slices](docs/design-docs/chatgpt-provider-slices.md).

- **Artifact publishing.** Initial global Artifacts library, agent publication, stable/revisioned viewer and content URLs, Settings and basic previews deployed. Office conversion, isolated interactive HTML and separately authorized revision-scoped guest sharing implemented. Follow-up: multi-file packages. External HTTPS ingress is operator-configured. [Reviewed design](docs/design-docs/artifact-publishing-proposal.md) · [Implementation slices](docs/design-docs/artifact-publishing-implementation-plan.md).
- **Searchable chat model picker.** Classify provider-reported and bound model capabilities, isolate unknown models, display a persistent three-model recent list and provide responsive local search.
- **Markdown and artifact thumbnails.** Render immutable Markdown in every viewer, add source mode, share-safe guest rendering and lazily loaded visual cards. Rich previews gate card thumbnails and optional local converters.
- **Artifact presentation.** Direct artifact URLs mount a content-focused viewer, opened in a browser tab or a separate native webview. The library and source chat stay in the workspace.

- **Local response read aloud.** Initial daemon-owned offline TTS, saved-reply controls, local voice setup, and desktop/web playback deployed. VibeVoice GPU profile deployed and the loopback adapter validated. Follow-up: native streaming and Piper runtime validation. [Design and sequential plan](docs/design-docs/local-read-aloud-proposal.md).

- **Botworks brand and adaptable desktop.** Approved icon, borderless window chrome, Pocket, Focus, Workbench and Monitor modes. [Frozen visual reference](docs/design-docs/botworks-reference/README.md) and [OpenSpec implementation slices](openspec/changes/rebrand-botworks-adaptive-workspace/tasks.md).

- **Outputs, Log and context window.** Implemented and packaged inspector simplification with event-driven context usage visualization beside the composer model selector. [Design and sequential plan](docs/design-docs/context-window-inspector-plan.md).

- **Novice journey redesign.** Implemented and packaged approved prototype across eleven sequential slices (full backend verification blocked by host inotify limit) covering bottom composer/model selection, first answer, Agents directory, three-step creation, contextual configuration, work and recurring tasks. [Implementation plan](docs/design-docs/novice-journey-implementation.md).

- **Workspace operations enhancement.** Approved OpenBot-inspired workspace refinement, delivered in six sequential slices. [Design and slice plan](docs/design-docs/workspace-operations-enhancement.md).

- **Programmatic agent access.** SSH guidance, bidirectional stdio JSON-RPC and recoverable goal submissions are delivered and archived. ACP remains a [draft profile](openspec/changes/archive/2026-12-18-add-programmatic-agent-access/acp-draft.md).
- **Connectors.** The synthetic and local managed read-action milestones, scoped setup and lifecycle, compact workspace, reviewed imports and versions, action discovery and Linux automatic resume are delivered and archived. See the [connector delivery record](docs/design-docs/connector-delivery-record.md).
- **Live provider rollout.** The Telegram simulator passes its round trip. The live test bot, allowlisted chat, data/egress approval, secret handoff and unknown-delivery procedure remain pending. The original unchecked live-trial task is preserved in the [archived change](openspec/changes/archive/2026-12-18-add-telegram-bot-connector/tasks.md). General live OAuth, provider secret handoff, webhook/source provisioning, dependency installation and effectful managed actions require provider-specific runtime profiles.
- **Connector transport and delivery extensions.** Generalized inbound retry/buffering and remote or broker transport bindings remain future slices 12–13. [Delivery plan](docs/design-docs/connector-delivery-plan.md).

- **Chat media rendering.** Fix the native publication regression by separating the desktop executable and dedicated bridge client and allowing guarded explicit research script publication. Proposed common reply-owned asset resolution for Markdown images, safe inline HTML and native result cards, followed by legacy reply recovery and a separately designed HTML artifact viewer. [Design proposal](docs/design-docs/chat-media-rendering-proposal.md).

- **Future workspace plugins.** Explore standalone Karta pages such as a Kanban board with its own navigation and shared board operations for people and agents. Keep this separate from integration ingress and in-response Generative UI.

- **Agent creation, editing, and Soul.** Includes the two-page Configure agent editor with a shared save and compiled prompt. [Design and implementation](docs/design-docs/agent-authoring-proposal.md) and [approved UX brief](docs/design-docs/agent-creation-and-soul.md).

- **Shared agent prompt authoring.** Implemented. [OpenSpec change](openspec/changes/archive/2026-12-16-unify-agent-prompt-authoring/proposal.md) for a single daemon-backed compiler shared by Create, Configure, and named-agent runs.

- **Frontend bundle size.** The frontend check reports bundle sizes and warns
  above the reference values during the refresh. The
  [bundle budget script](scripts/ui-budget.sh) can enforce them on demand.

## Composer working animation

**Implemented.** The approved traveling ray appears in Quick Chat and agent chats on
the web and Wails desktop. A short violet, pink, gold, mint, and blue trace
travels clockwise around the composer input that contains Attach, the message
field, Stop, and Send.

### Behavior

- Repeat the 4.6-second lap for a new run in the visible conversation until
  the reply finishes. A keyboard-accessible composer button pauses or resumes
  the ray while the run continues. While paused, show the static outline.
  Keep the existing textual status and keyboard focus indicator.
- Acknowledge a local send when the run request is dispatched. A rejected
  request clears the effect. Selecting files, staging uploads, and idle draft
  edits leave the composer idle. Steering a live run leaves its current
  effect in place.
- Use the selected conversation's local send and confirmed engine activity.
  A live start from another client or a schedule can start the lap in the
  visible conversation. Opening a conversation with an established run,
  reconnecting to that run, or replaying its events shows its static state.
- Clear the effect when the run completes, fails, is interrupted, or is
  confirmed stopped. A stop request keeps the working state until the
  outcome is known. Switches clear the previous conversation's state
  immediately. When connectivity is lost and activity becomes unverified,
  wait for a fresh snapshot before showing a working outline again.
- Reduced motion uses the static outline from the first frame. High Contrast
  uses a solid outline with its theme's existing contrast treatment. When
  the window is hidden, end the lap and retain only the confirmed static
  state upon return.

### Implementation

1. In [Chat.svelte](agent-jk/ui/src/features/chat-stream/Chat.svelte), derive
   the composer state from the existing session and send signals. Reuse the
   verified activity already reported by
   [StopRun](agent-jk/ui/src/features/chat-stream/StopRun.svelte) and the
   session timeline. Make terminal evidence take precedence over a stale
   roster flag or a pending request that is still unwinding. Track the run
   identity through the optimistic-to-confirmed handoff so the lap starts
   only once. Keep the existing API and Stop behavior.
2. Render a decorative, pointer-transparent overlay on the composer form.
   Follow the form's existing radius through multiline input and resizes.
   Consume semantic color roles from the theme registry with matching
   fallbacks. Keep the animation independent of message deltas and tool
   steps, with the existing outline and spacing available if animation
   support is missing.
3. Add focused tests for an idle draft, canceled upload, attachment-only
   send, the local-to-confirmed handoff, an external start, steering,
   terminal states, switching sessions, and reconnect replay. Verify multiple
   laps through thinking and response streaming, pause and resume, reduced
   motion, High Contrast, keyboard focus, and typing or dropping files while
   the overlay is visible.
   Run the frontend build and browser suite, then verify the animated and
   static states in real Wails WebKit with both Signature schemes and a
   narrow composer.

- **Connector usability.** The connector workspace uses compact installed rows, consistent detail tabs and reviewed README usage guides. Eligible packages offer install and enable together by default, with explicit agent and scope approval and automatic resume on qualified hosts. Other packages retain account setup and managed-launch prerequisites.

## Model reasoning effort

1. Discover provider-bound effort levels, including Ollama native thinking metadata.
2. Validate the selected effort at chat admission and carry it through the lean and agent model adapters.
3. Add an accessible effort control to the searchable composer model picker and remember preferences by conversation and model.
4. Verify supported and unsupported levels, streaming and repeat tool calls, mobile layout, and the desktop build.

## Composer action refinement

- Reserve a single right-hand slot for Send, Starting, Stop, or Stopping. A verified active run shows an additional Send update action only when its draft can be submitted.
- Move per-run animation pause and resume to the Working disclosure and add a persistent Appearance setting for the animated outline.
- Bind explicit steering to the verified run attempt. Pending or unavailable run state disables new submissions, and a stale update keeps the draft.
- Verify idle, active, steering, stop failure, terminal focus, reduced motion, preference round trips, and 44px mobile targets.
