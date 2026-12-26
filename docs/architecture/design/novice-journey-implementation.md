---
id: docs.architecture.design.novice-journey-implementation
title: Novice journey implementation plan
type: design
area: architecture
status: active
summary: The implementation plan for the novice journey: what a first-time person sees, and in what order.
tags: [reference, memory, connector, skills, chat, svelte]
updated: 2026-12-19
---
# Novice journey implementation plan

**Status:** Implemented and packaged. Desktop, browser interaction, product conformance and hygiene checks passed. Full backend verification is blocked by the host inotify instance limit.

The approved [interactive prototype (`../../.review/karta-ux-journeys/index.html`) is the visual reference for this change. The [journey brief (`../../.review/karta-ux-journeys/brief.md`) contains the discovery evidence, user intent and validation hypotheses. The prototype uses illustrative data. Production screens must display real daemon-backed state and preserve the existing workspace's behavior.

The intended audience is a person familiar with AI chat who is using Karta for the first time. Their first success is a useful answer. Then they can create a reusable agent, complete work, use its results and schedule repeat tasks.

## Approved interaction decisions

- Keep the existing Signature workspace visual identity, rail, Chats sidebar, rounded workspace frame and responsive drawers. The conversation remains the primary task surface.
- Anchor the composer at the bottom in empty, first-answer, agent, live and completed chat states. Place the existing model selection control inside the composer beside Send. Keep Attach, Agent, Skill, Stop, queued steering and accessibility paths available.
- Preserve the existing Work, Context and Outputs inspector tabs and their functional content. On desktop the inspector docks to the right; narrow layouts use the existing drawer. Respect persisted layout choices.
- The Agents destination always presents the agent directory. Agent selection opens the approved overview. A distinct Create agent action starts creation. Row actions start a chat or configure the selected agent.
- Simplify the creation experience into Purpose, Workspace, Review. Keep the existing detailed instruction authoring capabilities accessible and use the daemon's inspect, draft, preview and commit semantics.
- Add contextual actions after useful work so the user can create an agent for a repeatable task or schedule the same task.
- Manage skills, connectors and memory through existing product destinations, with navigation that returns the user to the originating work.

## Delivery order

Each slice is a working vertical change with its own acceptance demonstration. Implement in order, check its focused behavior, and integrate against the production UI before starting the next slice. The earlier [workspace operations enhancement](workspace-operations-enhancement.md) has already delivered much of the conversation, inspector and result infrastructure. Use those implementations as the baseline.

### Milestone A — First useful answer and familiar navigation

#### Slice 1 — Chat composer and workspace parity

**Outcome:** All conversation states match the approved [first response (`../../.review/karta-ux-journeys/03-first-answer.png`), including the bottom composer, inline model picker and three inspector tabs.

- Move the existing `ModelPicker` from the header into `Chat.svelte` through the app's existing model selection callbacks. Keep one mounted model selector for the active composer. Preserve loading, missing-model and retry states, effective model precedence and per-conversation override behavior. Update the existing focus/recovery target to the picker in the composer.
- Keep the transcript independently scrollable with the composer docked. Preserve the working animation, attachments, draft revisions, skill/agent discovery, stop and steering. The controls must remain reachable in narrow layouts and with long model names.
- Reuse `ContextPanel.svelte`, Work/Context/Outputs state and existing layout preferences. Match the prototype's placement using semantic tokens. Retain keyboard tabs, resize handles, drawers, and the single conversation event stream.

**Acceptance:** Switching conversation or model affects only the intended next submission; a live admitted run remains bound to its existing model. A long first reply scrolls above a visible composer. Work, Context and Outputs are operable with keyboard and pointer at desktop and narrow widths. Missing and long model labels remain usable without unwanted horizontal overflow.

**Primary files:** `app/App.svelte`, `features/chat-stream/Chat.svelte`, `shared/ui/ModelPicker.svelte`, existing layout and inspector components as needed.

**Focused checks:** `models.spec.ts`, `chat-streaming.spec.ts`, `chat-attachments.spec.ts`, `workspace-panels.spec.ts`, `workspace-operations.spec.ts`, composer motion and layout unit tests.

#### Slice 2 — First launch and contextual model setup

**Outcome:** A new user can get their first answer from [Quick Chat (`../../.review/karta-ux-journeys/01-first-launch.png`) without learning the provider-management interface first.

- Add the proposed welcome copy and example prompts to the existing empty Quick Chat state. Example selection fills the draft for review. Show the connection action when no usable model is configured; a ready user can send immediately.
- Add the [guided model connection (`../../.review/karta-ux-journeys/02-connect-model.png`) from the composer prerequisite. Offer on-device and online service choices, actual endpoint and credential fields, connection result, discovered model selection and return to the originating conversation.
- Reuse provider management and model discovery functions. A provider creation followed by a failed test is represented as a saved provider requiring attention; a retry must edit or retest that provider rather than creating duplicate entries. Keep advanced provider configuration and existing credential sources available. Communicate model locality accurately. Any required API extension is implemented contract-first in this slice.

**Acceptance:** With an existing usable model, ask and receive an answer without setup. With none, type a draft, connect a local or remote provider, recover from a failed discovery, select a real available model and return with the exact draft intact. Credentials are handled through the existing daemon and keyring policy. A stale async test result cannot select the wrong provider/model.

**Primary files:** `features/settings/Providers.svelte`, provider/model shared API functions, `app/App.svelte`, `features/chat-stream/Chat.svelte`.

**Focused checks:** `providers.spec.ts`, `models.spec.ts`, `model-metadata.spec.ts`, `workspace-operations.spec.ts`; daemon provider contract tests if the API changes.

#### Slice 3 — Agents directory and chat selection

**Outcome:** The rail's Agents action always opens the [directory (`../../.review/karta-ux-journeys/agents-directory.png`), including when the roster is empty or an agent is already open.

- Refine `AgentsHub.svelte` directory rows to the prototype with name, purpose, workspace/model metadata, New chat and Configure. Keep the existing agent overview as the row destination. Supply the [empty directory (`../../.review/karta-ux-journeys/agents-empty.png`) with Create your first agent.
- Make navigation explicit. The rail always returns to the directory; the sidebar's agent affordances and global search open the selected profile or conversation according to their existing purpose. Preserve repeated selection, deep links, focus restoration and safe handling of unsaved edits. Create is an independent action.
- Refine New chat's choices to make general chat, existing agents and the applicable ward-default behavior understandable. Keep Quick Chat as the familiar persistent entry.

**Acceptance:** From fresh, populated and failed-loading rosters, the rail opens the correct directory state. Select either of two real agents, return to All agents, select the same or a different agent, launch a fresh chat or open Configure. Canceling Create returns to its origin. Companion-only agents remain governed by the existing roster eligibility.

**Primary files:** `features/agents/AgentsHub.svelte`, `app/Sidebar.svelte`, `app/App.svelte`.

**Focused checks:** `agents-settings.spec.ts`, `agent-chats.spec.ts`, `agent-chat-workspace.spec.ts`, `workspace-operations.spec.ts`, sidebar and workspace panel tests.

### Milestone B — Create and understand an agent

#### Slice 4 — Three-step agent creation and workspace inspection

**Outcome:** The first two creation steps present the approved [Purpose (`../../.review/karta-ux-journeys/04-purpose.png`) and [Workspace (`../../.review/karta-ux-journeys/05-workspace.png`) screens.

- Consolidate navigation in `AgentForm.svelte` into three meaningful steps. Start with name and purpose, with the generated handle editable in details. Preserve validation and prevent collisions with existing agents.
- Derive the suggested workspace from the daemon-provided vault location and intended ward name, and show the real destination. Give the user a clear way to choose a different location. Preview actual effective model locality and memory/rich-response settings. Keep detailed advanced options accessible.
- Run the existing inspection before any model-generated instruction draft or commit. Reuse inspection results only for the exact current destination/fingerprint. Preserve adopt/relink/recreate/replace actions, saved instructions and known model policy, with existing explicit confirmations. A change to location or identity that changes the inspection key invalidates dependent work.
- Retain a functioning detailed authoring path and the existing final save behavior while restructuring the guided pages. Complete the streamlined review and submission integration in slice 5.

**Acceptance:** Back and Continue preserve fields. Invalid names, missing folders, existing folders and failed inspections show actionable errors. A stale inspection cannot authorize a changed destination. The user can explain the workspace path and what local/remote model choice means. Existing detailed creation still completes successfully at the end of this slice.

**Primary files:** `features/agents/AgentForm.svelte`, `agent-form-rules.ts`, existing setup API, `WardLocations.svelte` where reused.

**Focused checks:** `agents-settings.spec.ts`, setup conformance scenarios, existing name, ward setup and locality tests.

#### Slice 5 — Review, generated instructions and contextual creation

**Outcome:** Finish the three-step flow with the approved [Review screen (`../../.review/karta-ux-journeys/06-review.png`) and create a real agent from a useful conversation or a blank purpose.

- Provide a concise, editable instruction review backed by the actual authored fragments. Keep detailed Identity, Goal, Soul, Procedure, Workflow, Guardrails, Verification, Tools & memory fields accessible and retain the daemon-compiled prompt. Ensure every review edit updates the material actually committed.
- Current draft endpoint supports section-specific generation. Coordinate explicit draft requests through the existing inspected-location and default-model policy. If a single coherent draft requires a batch operation, extend the contract and daemon implementation in this slice, including per-section validation and stale-response handling. Provide a manual authoring fallback for unavailable model generation.
- Add the contextual Create an agent action after a useful response. Prefill a user-reviewable purpose from the chosen task, with no silent transfer of unrelated transcript or attachments. The user explicitly approves suggested instructions before commit.
- Use the existing commit setup operation and revision/fingerprint validation. Successful creation refreshes the roster, opens its overview, and offers New chat. Handle lost responses/retries through the existing idempotent commit behavior. Cancel returns to the originating directory or conversation; failure retains edited fields.

**Acceptance:** Complete a new agent through Purpose → Workspace → Review, type or edit actual instruction fragments, see their compiled result, create once, and open a separate chat. Test generation failure, stale draft, invalid compiled preview, commit retry, prior saved-instruction adoption and declined replacement. Existing agents remain editable with their original instructions and policy.

**Primary files:** `AgentForm.svelte`, `AgentsHub.svelte`, `Chat.svelte`, app navigation callbacks, existing agent draft/preview/setup services and generated clients if required.

**Focused checks:** `agents-settings.spec.ts`, `agent-chat-workspace.spec.ts`, `workspace-operations.spec.ts`, daemon agent draft/prompt/setup tests, product conformance for real setup.

#### Slice 6 — Agent overview and direct configuration

**Outcome:** Refine the [approved agent overview (`../../.review/karta-ux-journeys/07-agent-overview.png`) and make capability rows navigate to the relevant configuration section.

- Reuse `AgentOverview.svelte` and the existing profile header. Align current activity, recent outputs, needs attention, capabilities and schedules with the approved hierarchy. Real empty states explain relevant next actions. Show actual settings and activity from daemon responses.
- Group ordinary configuration by purpose and behavior, workspace and model, memory and response format, skills and connections. Keep advanced prompt, policy and runtime controls available. Deep-link to the clicked capability through app navigation and existing feature-local state.
- Track entry origin so configuration from a chat returns to that exact chat and configuration from the directory/profile returns to the intended agent. Preserve draft, viewport, focus, revision conflicts, dirty discard and save recovery.

**Acceptance:** Every capability row reaches its intended destination, including skills/connectors. A running agent retains its live chat while configuration is open. Save, cancel and failed save preserve the appropriate state; returning to the overview displays updated settings. Keyboard and narrow-screen paths work.

**Primary files:** `AgentOverview.svelte`, `AgentsHub.svelte`, `AgentForm.svelte`, `ChatAgentEditor.svelte`, app routing and contextual feature callbacks.

**Focused checks:** `agent-chat-workspace.spec.ts`, `agents-settings.spec.ts`, `workspace-operations.spec.ts`, `agent-chats.spec.ts`.

### Milestone C — Work, results and reuse

#### Slice 7 — Live work, intervention and contextual recovery

**Outcome:** The [working screen (`../../.review/karta-ux-journeys/08-working.png`) makes the current task legible and controllable while preserving the existing run infrastructure.

- Reuse durable goal-plan state, timeline, run progress and composer steering. Match the prototype's inline progress structure and Work inspector presentation using actual step state. A run without a plan displays relevant activity rather than invented progress.
- Refine queued instruction text, withdrawal, Send now and Stop affordances. Keep the current exact-run stop-and-submit logic, persisted draft revision and uncertain-delivery recovery.
- Turn actionable failure/attention states into a specific recovery destination, including model setup, missing agent capability or connector readiness where the daemon provides that reason. Return to the originating conversation. Resume only when the existing runtime operation permits it.

**Acceptance:** Observe a real or scripted run through acceptance, completion and cancellation. Queue, withdraw and send immediately using the supported semantics. Verify failed stop, lost connectivity and reconnect/replay preserve the correct history and draft. A missing prerequisite links to its real resolution and returns to the task. No duplicate SSE subscription.

**Primary files:** `Chat.svelte`, existing steering and composer activity logic, `ContextPanel.svelte`, `App.svelte` attention/navigation.

**Focused checks:** `workspace-operations.spec.ts`, `chat-streaming.spec.ts`, `run-legibility.spec.ts`, `workspace-panels.spec.ts`, session/steering tests.

#### Slice 8 — Completed result and retrieval

**Outcome:** The [completed result (`../../.review/karta-ux-journeys/09-result.png`) emphasizes the real answer, available artifacts and clear actions.

- Refine existing result presentation using the approved transcript and Outputs inspector. Reuse the result renderer and preview, copy, export, explicit save-to-ward, files and source links. Show actual saved destination and failures; retain overwrite refusal.
- Preserve jump-to-message, pinned chat and global search behavior. Add result-title search only if required to support the agreed retrieval journey and actual indexed data permits it. If it needs new API or indexing behavior, scope that change within this slice with contract-first implementation.
- Expose the contextual Schedule this task action for eligible completed agent work. Wire the real schedule handoff in slice 9; until then use an existing working scheduling entry only if it can preserve the intent.

**Acceptance:** Finish a task with a saved result card, inspect it in Outputs, copy or export, save to the actual workspace where permitted and reopen the originating answer after a refresh. Exercise empty, failed, unavailable and conflicting save states. Verify source presentation does not claim inputs were read without recorded evidence.

**Primary files:** `Chat.svelte`, result components and actions under `shared/ui/surface/`, `ContextPanel.svelte`, app search/navigation.

**Focused checks:** `workspace-operations.spec.ts`, `session-panel.spec.ts`, result and attachment browser tests, ward result-save tests if changed.

#### Slice 9 — Schedule from successful work

**Outcome:** The user can turn a completed agent task into a [recurring task (`../../.review/karta-ux-journeys/10-schedule.png`), then find its [confirmed schedule (`../../.review/karta-ux-journeys/11-scheduled.png`).

- Use an explicit app-level handoff to the existing schedule editor with the selected task/goal and eligible agent prefilled. User can edit the task, name, repeat cadence, day/time and model before saving. Preserve the existing schedule editor and expert cron/missed-run settings.
- Display the actual scheduler timezone and a next-run preview derived from the same cron semantics as the scheduler. Verify the current contract supports an authoritative preview; if not, add the bounded preview operation contract-first. Avoid a browser-local prediction that differs from daemon scheduling.
- Commit only after the user confirms. Display durable schedule state, actual next fire and history; link errors to actionable configuration. Returning to chat retains the original conversation.

**Acceptance:** Schedule a completed task for the intended weekday/time, verify daemon next fire including timezone and calendar edge cases, reopen/edit it, and open its dedicated conversation history. Invalid or unavailable agents/models and save errors retain the form without creating duplicate schedules.

**Primary files:** `features/schedules/Schedules.svelte`, `app/App.svelte`, contextual result action, `daemon/scheduler` and contract only if needed for preview.

**Focused checks:** `schedules.spec.ts`, `workspace-operations.spec.ts`, scheduler and contract conformance if changed.

#### Slice 10 — Contextual skills, connectors and memory

**Outcome:** Users can resolve a capability need from the agent or task and return to their work.

- Link skill and connector capability rows and actionable attention items to existing management destinations. Preserve install review, actual readiness, scope/agent binding, operator boundary, mobile activation policy and explicit approval for external effects and managed package execution. Distinguish installed from actually available to the agent.
- Link memory and workspace context to the existing browse/inspection views, with the current read-only memory capability and explicit ward operations. Return navigation preserves the origin.
- Use current connector and skill descriptors and memory records. No prototype placeholder, invented app catalog or automatic authorization becomes shipping behavior.

**Acceptance:** Import a supported skill through review, inspect a connector's readiness and scope, correct a supported missing prerequisite and return to the right agent/chat. Cancel or deny setup without modifying the original task. Verify memory browse stays read-only and workspace inspection respects ownership.

**Primary files:** `features/skills/Skills.svelte`, `features/connectors/`, `features/memory/Memory.svelte`, agent overview and app route callbacks.

**Focused checks:** `skills.spec.ts`, `mcps-skills.spec.ts`, `connectors-settings.spec.ts`, `memory-browse.spec.ts`, connector and ward conformance when applicable.

### Milestone D — Integrated delivery

#### Slice 11 — End-to-end verification and product delivery

**Outcome:** The approved journey works coherently on packaged Karta with real product data.

- Walk the entire journey from a throwaway home with no agents or providers, and a separate populated home. Use scripted/local model and connector fixtures for deterministic tests. Verify first answer → directory → create → overview → agent chat → work → result → schedule and the alternate direct entry paths.
- Compare rendered screens to the approved prototype at desktop and narrow widths, both Signature schemes and applicable High Contrast/reduced-motion states. Verify keyboard, focus, error and cancellation paths, long text, loading and reconnect. Record screenshots of actual production rendering.
- Run relevant frontend, backend, contract, desktop and verification checks listed below, fix relevant regressions, and run the repository-required read-only reviewer. Update product docs to describe actual shipped behavior and record the completed slices. Build the production desktop binary and verify its embedded UI, then restart the app when appropriate.

**Acceptance:** All applicable checks pass after the final edit. The novice can complete the agreed journey without coaching in a follow-up usability test, and any remaining usability findings are captured with observed evidence. Integration and review findings are resolved according to the repo definition of done.

## Verification and delivery contract

- Every slice runs its relevant Svelte check and focused browser tests after its final edit. Use existing fixtures where possible and add regression coverage for new interactions and edge cases.
- At integration run `task check:frontend`, `task test:frontend`, `task build:desktop`, `task test:desktop`, and `task verify`. Where API changes occur, update `contracts/openapi.yaml` first, run `task codegen` and relevant daemon/product conformance checks. Follow the existing repository policy for contract-change verification.
- Test real state transitions, not only visually populated fixtures. Keep the existing token registry, FSD boundaries, layout preference ownership, daemon-owned storage, generated API types, Timeline/SSE and credential policy.
- No task is marked complete merely because code compiles. A blocking environment failure or unrelated gate failure is recorded with its exact command and cause, and independent checks continue. The earlier workspace work encountered a host inotify limit and a pre-existing contract declaration gate; recheck those conditions against the current tree during delivery.
- Retain the user's worktree changes. Scope edits to the approved slice, with no unrelated formatting or feature churn.

## Priority and handoff

Milestone A is the first usable stopping point and addresses the user’s latest prototype feedback directly. Milestone B delivers the largest simplification, replacing the ten-step default creation journey with three guided steps. Milestone C completes recurring work and contextual recovery. Milestone D validates the whole experience and packages it for the desktop.

The approved design is implemented in the product workspace. The table records the remaining integration work.

| Slice | Status |
| --- | --- |
| 1. Chat composer and workspace parity | Implemented |
| 2. First launch and model setup | Implemented |
| 3. Agent directory and chat selection | Implemented |
| 4. Three-step creation and workspace inspection | Implemented |
| 5. Review, generated instructions and contextual creation | Implemented |
| 6. Agent overview and direct configuration | Implemented |
| 7. Live work, intervention and recovery | Implemented |
| 8. Completed result and retrieval | Implemented |
| 9. Schedule from successful work | Implemented |
| 10. Contextual skills, connectors and memory | Implemented |
| 11. End-to-end verification and product delivery | Delivered; full backend verification blocked by host inotify limit |

## Implementation evidence

- The composer uses the existing catalog-backed picker and per-conversation model override. It opens upward from the bottom composer, leaving the three-tab inspector and its persisted layout state intact.
- Guided model connection saves through the existing provider API and keyring, refreshes that provider's actual model catalog, and returns to the same conversation. A failed connection retains the saved provider for correction or retry.
- Agents directory and creation retain the chat index. The default creation route presents Purpose, Workspace, Review, and offers the prior detailed authoring mode separately. Starter instruction fragments are editable, with optional per-section model drafting after workspace inspection. The compiled preview corresponds to the current authored fields.
- Capability navigation targets the relevant editor settings or existing management destination, with a return to the agent. Existing live run, steering and result mechanisms remain in use. Result actions use the user-facing workspace term. Global retrieval continues to use conversation, agent and skill search and the Outputs inspector; an independent global output index is outside the implemented scope.
- Contextual scheduling uses the selected completed task, named agent and model where known. The new preview operation invokes the same daemon scheduler and returns the daemon-local next fire. The schedule is only created on confirmation.
- Actual UI screenshots from the browser are available in `.review/karta-novice-implemented/`. They use mocked local API data for the visual review.

### Integration checks

The desktop package was rebuilt and started successfully, and the live daemon returned a next-fire preview with its actual local timezone. The Chromium suite passed 303 of 304 scenarios on the final broad run; the remaining failure was an outdated sidebar test locator after the approved directory retained the chat index. The corrected test passed in the final 33-test focused suite, which also covered the final guided creation, connection retry, configuration links, task handoffs and schedule preview. All 132 frontend unit tests passed. The real WebKit desktop suite passed after the result-card test explicitly scrolled its lazy-loaded image into view.

The read-only reviewer rechecked the provider locality, guided review and schedule navigation fixes and reported no outstanding critical or high-priority findings. The backend verification initially encountered the host's inotify instance limit in provider and registry watcher tests. A standalone serial verification passed the engine provider and registry suites, then encountered the same host resource limit in daemon boot and catalog tests. The failing boot cases passed in isolation with one parallel test; the existing catalog refresh test still failed to allocate its watcher even in an isolated run. The real daemon and product conformance suites, standalone product tests, targeted race-enabled schedule handler tests, frontend check/build and hygiene ratchet passed. The production desktop package was restarted and answered health checks and the schedule preview operation. Human novice usability validation remains a follow-up observation exercise.
