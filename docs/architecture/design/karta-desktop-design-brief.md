---
id: docs.architecture.design.karta-desktop-design-brief
title: Karta desktop design brief
type: design
area: architecture
status: active
summary: The design brief for the Karta desktop window: its operate-first stance, the surfaces it shows and the visual direction.
tags: [reference, memory, chat, desktop, wails, frontend]
updated: 2026-12-14
---
# Karta desktop design brief

**Mode** Operate

**Design direction** A conversation-first desktop workspace with visible agent identity and work history when it matters.

**Scope** Chats, Agents, agent creation, Schedules, Memory, Settings, and the Work/Context inspector. This is a design brief for a follow-up pass.

## The visual diagnosis

Karta has the right rooms. The weakness is what competes for attention inside them. A normal answer can sit inside a green frame with a “The answer” badge and a “Narration” badge, above a dashed running-state box. The chat title, model control, delete, theme, inspector toggle, Run details, and composer note occupy separate levels of chrome. Each decision is defensible in isolation. Together they give the controls and labels more visual weight than the conversation.

The empty Quick Chat view exposes the cost. Its center asks the user to pick a model, the header says there are no models, and the composer repeats the instruction in a disabled input. The one thing the person needs to do belongs at the point where they are blocked. The same problem recurs in Settings and Memory when implementation details appear before an actionable state.

Keep the four destinations, agent-grouped chats, native Wails frame, a distinct Quick Chat, persistent Work history, and YAML-backed agent definitions. The recently fixed selector sizing and restrained selection states are the baseline.

## Hermes as a reference

| Reference | What Karta should take from it |
| --- | --- |
| Chat sidebar variant and sidebar header | Keep navigation, conversation list and conversation visually distinct. Make New chat easy to find, keep active rows quiet, and keep secondary controls out of the main visual path. |
| Agent directory | Lead with a recognizable agent, its purpose, and its next action. Keep the directory separate from conversation history. |
| Shared forms | Reuse control sizes, validation styling and dialog geometry. Treat search and simple choice controls as compact native utilities. |
| Conversation typography and theme model | Give reading its own hierarchy inside the transcript. Keep palettes and component behavior separate so visual refinements work across themes. |

Use Hermes chiefly for the window structure, navigation rhythm and control restraint. Karta’s own visual identity should come from its agent marks and how an answer leads back to the work that produced it.

## Proposed visual system

- **Three surfaces.** The left rail is the quietest layer, the chat list or inspector uses a secondary surface, and the conversation uses the clearest reading surface. Give each pane one separating edge. Reserve filled cards for things people can act on or inspect.
- **One toolbar.** Keep the title and model, then the inspector at the far side. Place Clear conversation and other infrequent actions in a labeled menu. Appearance has a home in Settings. Use a split New chat action so the default action and its agent choice read as one control.
- **A reading scale.** Start with Inter or System UI from the existing font setting. Try 13 px chrome, 14 px lists and forms, and 15–16 px transcript text at roughly 1.5 line height. Align the composer to the same reading column as messages, targeting about 65–75 characters per line when space permits.
- **Restrained color.** Start the comps in Graphite light and dark. Use quiet selected fills and stronger labels or icons. Keep green for confirmed success, amber for attention, and red for failure or destructive actions. Let agents have modest, stable marks using existing names or initials and theme-safe tones. Validate the same system in Warm Paper, Midnight Indigo, and High Contrast.
- **Quiet interaction.** Keep the existing fast hover timing. Give pointer and keyboard focus distinct treatments, with visible keyboard focus on every control. Make resize, sidebar collapse, and dialog behavior predictable at minimum size.

## Surface brief

| Surface | Direction | Test of success |
| --- | --- | --- |
| Chats and Quick Chat | Keep Quick Chat at the top of history. Put New chat and the agent chooser together. Use human labels for conversation groups and present agent chats under their agent. At first launch, give a single actionable model/provider setup control next to the composer. | A person can see where they are, who will answer, and how to send the first message. The minimum-width layout preserves the title and composer. |
| Transcript | Render regular replies as text in the conversation canvas. Reduce the high-contrast user bubble, remove decorative answer and narration labels, and use one plain status line for active, completed or interrupted work. Keep explicit labels when a result is genuinely partial or limited. | In a finished turn the result is the first thing the eye reads. During a run, progress and Stop are easy to find. |
| Work and Context | Make a short “View work” link beside the answer or status open the existing inspector at the relevant turn. Use rows for plan steps, tools and delegation, with time and outcome aligned. Keep traces available on demand. Collapse or drawer the inspector before squeezing the transcript. | Users can follow a result to its durable run history, locate a failed delegation and return to the same scroll position. |
| Agents | Compare agents in a line-oriented roster with stable marks, readable descriptions, and predictable Chat and Configure actions. Retain a single, clearly labeled Create agent entry point in the directory. | Users can tell similar agents apart and start the intended kind of chat without opening multiple profiles. |
| New agent | Lead with Display name, purpose and instructions. Show the file name or derived handle near identity, with an editable Name when needed. Keep model pin, folder/ward binding and capabilities in Advanced. Retain an accessible YAML preview, collapsed by default or behind a tab at 960 × 640. | Create a minimal agent quickly. A power user can still inspect the exact authored definition. Validation sits next to the affected field and the footer stays visible. |
| Schedules | Use rows with name and next run as the first read, then cadence, agent and state. Use plain intervals with Advanced cron, real agent/model pickers, and a calculated next-run summary. Open the schedule’s own history. | A person can confirm when it will run, which agent will run it, and find that run afterward. Test error, offline, skipped and catch-up states. |
| Memory | Lead with search and keep Records and Connections as distinct views. Show result text first, then type, source and a readable timestamp. Reveal match explanation, confidence and backend lanes on demand. Keep related records and source conversations one action away where available. | Search a known fact, understand what was stored and follow its source without learning recall internals. |
| Settings | Give preferences a single clear surface and a single close/back mechanism. Group Appearance controls as compact rows with one useful preview. Make Providers the obvious path from a blocked composer. Place low-frequency catalog and diagnostics details under Advanced while preserving access. | The same model setup path works from first launch and Settings, and changing a font or theme can be judged in context. |

## Order of work

1. **Chats, from first launch to finished answer.** Design three views together at 1280 × 800 and 960 × 640. Cover no model, an ordinary conversation, and an agent run with a failed delegation. Reduce the toolbar and transcript decoration together so the result occupies the attention that is freed.
2. **Agent identity and creation.** Carry the same agent mark through the roster, chat title and creation preview. Compare the default and advanced paths with a long name and a populated YAML preview.
3. **Schedules, Memory and Settings.** Use the same page heading, row, form, and empty/error patterns. Fix misleading schedule controls as part of making the surface trustworthy.

For build acceptance, check native Wails/WebKitGTK and Chrome at 1280 × 800 and 960 × 640, browser reflow at 390 px, extra-large text, light/dark/high-contrast themes, keyboard-only operation, and long agent names. Cover offline, loading, no results, errors, completed and interrupted runs with real or labeled fixture data. Preserve the existing theme registry, daemon-owned preferences and local data boundaries.

## Findings and evidence

**22/40 on the Operate rubric.** The strongest pieces are agent-grouped history, the keyboard-friendly dollar picker, and durable provenance in Work and Memory. First-launch recovery, scheduling and cross-surface consistency account for most of the lost points.

| Heuristic | Score out of 4 | Next improvement |
| --- | ---: | --- |
| Visibility of system status | 2 | F2, F3 and F11 make real outcomes visible. |
| Match to the real world | 2 | F4, F9 and F12 put user actions ahead of runtime vocabulary. |
| User control and freedom | 2 | F2, F5 and F8 improve navigation and reversible disclosure. |
| Consistency and standards | 2 | F5, F6 and F10 align dialogs, pages and inspection affordances. |
| Error prevention | 2 | F1, F5 and F12 keep configuration and interaction intent intact. |
| Recognition over recall | 2 | F2, F4 and F7 make routes and actions recognizable. |
| Flexibility and efficiency | 3 | F2 and F7 make repeat work predictable. |
| Aesthetic and minimalist design | 3 | F6, F8, F9, F10 and F13 remove competing chrome. |
| Recognition and recovery from errors | 2 | F3 and F11 distinguish failure, empty and unavailable. |
| Help and documentation | 2 | F4, F9 and F12 place guidance in the task. |

| ID | Priority | Surface and evidence | Proposed correction |
| --- | --- | --- | --- |
| F1 | P1 | The schedule form presents Agent and Model, but the submit handler checks the new payload for both before assigning either. [Schedule submit](../../../agent-jk/ui/src/features/schedules/Schedules.svelte#L38) | Carry selected values into create and edit. Verify those values against returned state. |
| F2 | P1 | Schedule History is depicted with a play icon. The row emits a schedule ID, but the shell callback opens the active chat. [Schedule row](../../../agent-jk/ui/src/features/schedules/Schedules.svelte#L120), [route callback](../../../agent-jk/ui/src/app/App.svelte#L265) | Label the action History and open the intended conversation. Give an unrun schedule an explicit state. |
| F3 | P1 | Failed Agent and Schedule list requests can appear empty. Schedule delete failure has no local feedback. [API client](../../../agent-jk/ui/src/shared/api/client.ts#L1360), [schedule delete](../../../agent-jk/ui/src/features/schedules/Schedules.svelte#L51) | Keep unavailable and empty distinct. Preserve the current list on failed refresh and show retry or delete failure in place. |
| F4 | P1 | Quick Chat tells users to pick a model even when the catalog is unavailable or a model is already selected. “Forever” undercuts the nearby Clear conversation action. [Quick Chat welcome](../../../agent-jk/ui/src/features/chat-stream/Chat.svelte#L665) | Use a composer-adjacent setup, retry, or ready state. Describe local persistence in terms of the user’s controls. |
| F5 | P1 | Opening New schedule leaves focus on its background trigger. Escape does not dismiss it. At browser stress sizes, its footer starts below the scroll. [Schedule dialog](../../../agent-jk/ui/src/features/schedules/Schedules.svelte#L129) | Use the shared modal behavior. Move and restore focus, support Escape, and keep actions in view. |
| F6 | P2 | Agents, Schedules and Memory start on different horizontal anchors. The generic header can remain largely empty except for utility icons. [Workspace header](../../../agent-jk/ui/src/app/App.svelte#L253) | Adopt one heading grid and give each toolbar action a reason to appear on that page. |
| F7 | P2 | The New chat button and agent recipient look unrelated. Agent row click starts a new chat, a neighboring chevron expands history, and the roster’s plus opens management. [Chats actions](../../../agent-jk/ui/src/app/Sidebar.svelte#L195) | Combine the first two affordances and clearly distinguish launching, browsing and managing. |
| F8 | P2 | Agent Create devotes a large pane to an initially empty YAML view. Configure gives advanced settings more prominence than instructions. [Agent form](../../../agent-jk/ui/src/features/agents/AgentForm.svelte#L200) | Use the same field order in both modes and make the YAML view easy to open when useful. |
| F9 | P2 | Memory introduces Alaya, semantic recall and internal matching terms before establishing what the user can find. [Memory page](../../../agent-jk/ui/src/features/memory/Memory.svelte#L87) | Put “Search what agents remember” and provenance first. Explain backend details on demand. |
| F10 | P2 | Agent context repeats across chat chrome. Run details and Work/Context have separate, low-discoverability entrances. [Run details](../../../agent-jk/ui/src/features/chat-stream/Chat.svelte#L298), [context footer](../../../agent-jk/ui/src/features/chat-stream/Chat.svelte#L875) | State agent and scope once and make the related work reachable from the turn itself. |
| F11 | P2 | Settings exposes a logging preview with controls that look actionable and a second agent roster. [Settings](../../../agent-jk/ui/src/features/settings/Settings.svelte#L37), [agent roster (`../../agent-jk/ui/src/features/settings/Agents.svelte`) | Give diagnostics a clear read-only presentation and link to Agents from Settings. |
| F12 | P2 | The scheduling form begins with cron and “missed fires.” The list pairs “Next fire” with “last run fired” rather than a readable time and outcome. [Schedule form](../../../agent-jk/ui/src/features/schedules/Schedules.svelte#L135) | Lead with a human-readable cadence and next occurrence, then disclose cron and missed-run policy. |
| F13 | P2 | A standard answer can carry a green enclosure and separate “The answer” and “Narration” badges. The adjacent activity box adds more framing. [Transcript markup](../../../agent-jk/ui/src/features/chat-stream/Chat.svelte#L707) | Render normal replies directly on the canvas. Keep one activity/status treatment and mark exceptional outcomes explicitly. |
| F14 | P2 | The light-mode Memory search placeholder measured about 3.4:1 contrast against the field at desktop and narrow widths. [Memory search](../../../agent-jk/ui/src/features/memory/SearchPane.svelte#L122) | Give search a persistent visible label and use a readable placeholder tone. |
| F15 | P3 | The Schedules empty state jumps from the page H1 to an H3. [Schedules empty state](../../../agent-jk/ui/src/features/schedules/Schedules.svelte#L100) | Use the next heading level or status text appropriate to the empty state. |
| F16 | P2 | At 390 px the Quick Chat title truncates to “Quick …” while the model and utility controls retain room. [Chat toolbar](../../../agent-jk/ui/src/app/App.svelte#L253) | Preserve the conversation title by moving secondary controls into overflow at narrow sizes. |
| F17 | P2 | All six agent descriptions were truncated in the default 1280 px directory fixture. The two reviewer entries are especially difficult to distinguish at a glance. [Agent directory](../../../agent-jk/ui/src/features/agents/AgentsHub.svelte#L142) | Make at least a short purpose readable in every row and collapse the grid before descriptions lose their meaning. |

A first-time user needs one recovery action where sending is blocked. A frequent operator needs to distinguish agent launch, past conversation and schedule history at a glance. A keyboard user needs the same enter, escape and return-focus behavior across creation dialogs. Those journeys should anchor the first review of any comps.

### Review coverage

I inspected the current embedded build in Linux Wails and Chrome with isolated homes and fixture data. The primary desktop captures were 1280 × 800 and 960 × 640. Chrome also exercised a 390 px browser viewport, and the independent design review checked intermediate and compact widths. Empty, populated, running, and failed-delegation states were represented. The published Wails window geometry was verified on Linux. macOS and Windows rendering are acceptance checks for the design pass.

The schedule findings reproduce with fixture data. Opening New schedule left focus on its launcher and Escape left the dialog open. A submitted schedule omitted the chosen agent and model. Its History action returned to Quick Chat in that fixture.

The independent detector scanned the Svelte source and ran in a headed Chromium fixture across Chats, Agents, Memory and Schedules at 1280 × 800 and 390 × 844. Its actionable findings were the Memory search contrast and Schedules heading level. Its other flags identified intentional Inter, the angular K brand mark, and structural left borders such as Markdown blockquotes. Keep those unless the surrounding design gives a specific reason to change them.
