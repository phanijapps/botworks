---
id: docs.architecture.design.context-window-inspector-plan
title: Outputs, Log and the context window
type: design
area: architecture
status: active
summary: The plan for the context-window inspector: showing a person what the agent produced, how it produced it, and how much the model can still work with.
tags: [reference, chat, session, timeline, desktop, frontend]
updated: 2026-12-19
---
# Outputs, Log and the context window

Status — Approved interactive prototype implemented and packaged for desktop.

## Desired experience

A first-time Karta user can find what the agent produced in the right pane, inspect how it produced those results when needed, and understand how much information the model can currently work with from the composer.

```text
 Conversation                                  │ Outputs       Log
                                               │ ━━━━━━━
 Agent: Here is your research summary.          │ Generated results
                                               │   Research summary
                                               │ Files
                                               │   report.md
                                               │ Sources and links
                                               │   3 sources
 ┌───────────────────────────────────────────┐ │
 │  Ask a follow-up…                         │ │
 │  +   Model ▾    ◔  Context  34%      Send  │ │
 └───────────────────────────────────────────┘ │
```

The two inspector tabs are Outputs and Log, in that order. Outputs is selected by default in both Quick Chat and agent conversations. It groups generated results, files and sources. Log retains the existing expandable per-turn work timeline, plans, tools, delegation activity, reasoning summaries and run totals. The conversation's existing tool-step link opens the relevant turn in Log. Agent participation from the old Context tab belongs in Log; deliverables belong in Outputs, including their missing or available status.

An explicit tab selection is remembered through the existing layout preference. An explicit jump from a message can temporarily reveal Log. Running an agent never interrupts a user reading an output.

## Context window

Place a compact, keyboard-accessible context meter beside the inline model selector. Its percentage refers to the estimated input tokens divided by the input budget reported by the engine. The control remains accessible when the inspector is closed. Before the first measurement it reads `Context —`. Clicking or pressing Enter opens a small anchored window above the composer.

```text
 ┌─────────────────────────────────────────┐
 │ Context window                       ×  │
 │ Main agent · Current conversation       │
 │                                         │
 │  43K of 128K estimated input tokens     │
 │  ███████████░░░░░░░░░░░░░░░░░░░░░░░░   │
 │  34% used                     85K free  │
 │                                         │
 │  12:41  Context compacted                │
 │         98K → 43K · ~55K reclaimed      │
 │                                         │
 │  Other agent contexts                  ▾ │
 └─────────────────────────────────────────┘
                   ↓
            ◔ Context 34%
```

Example values are illustrative. The actual window uses the latest context estimate and engine-enforced input budget for each execution. The root agent is shown initially. When delegations have their own measurements, users can inspect them individually. The budget excludes capacity reserved by the engine. The UI labels this as estimated input. If the budget is unknown, show the measured tokens without a percentage or free-capacity number. The input budget and the model's advertised full context size must retain distinct meanings. Historical measurements are identified with their execution and shown as last reported, especially when the selected model changes or a live run is disconnected. Context usage is a snapshot of the input to the model call; session-wide token consumption remains in Log.

### Meaningful motion

- On a new model call, the filled portion transitions to the reported estimate over approximately 220 ms. A single status label explains when the context is approaching its input budget. Threshold wording follows the current engine policy where known.
- When a new engine reclaim event arrives, the previous fill is visible as a faint outline and the solid fill smoothly contracts to the reported post-compaction estimate. The outline fades within 300 ms and a compact line records the estimated before/after values. Each unique compaction animates at most once.
- When the window opens, its surface appears from the meter's position with a short opacity and translation transition. At narrow widths it opens as a bounded sheet above the composer. Escape, the close control and outside activation dismiss it and restore focus appropriately.
- Replayed history, session switching, reconnect snapshots, completion and hidden windows settle directly into their latest known state. Reduced motion displays the same information immediately. Status changes are announced accessibly without reading every token update aloud.

The individual Log execution meters use the same engine request estimates. The desktop context window tracks each execution independently and retains its latest snapshot across bounded timeline history. A future category breakdown of instructions, history, tool results and memory would require measured category-level telemetry. The initial window shows the reported total and actual reclaim events.

## Sequential delivery slices

| Slice | Scope | Acceptance |
| --- | --- | --- |
| 1. Interactive prototype | Refine the current approved workspace mockup with two tabs, inline context meter, expanded window and a compaction demonstration. | Review normal, near-limit, reclaimed, unknown and narrow layouts before implementing. |
| 2. Inspector navigation | Reorder tabs, rename Work to Log, remove Context, update deep links, move agent participation into Log and preserve deliverable states in Outputs. Map persisted legacy `context` to Outputs and retain the stored `work` key for Log compatibility. | Outputs is the default, explicit preferences survive reload, tool-step navigation opens the correct Log turn, and keyboard tab navigation works. |
| 3. Context telemetry | Reuse `context-meter.ts` and the live timeline for a session-scoped context snapshot, budget and reclaim identity. Verify replay/live handling and prevent previous execution or model readings from leaking into the active view. | Accurate estimates for roots and children, missing-budget states, reconnect, session switching and deduplicated reclaim events. |
| 4. Composer meter | Add the compact context control next to the model picker with theme-aware meter and accessible labels. | Available in Quick Chat and agent chats, independent of right pane visibility, fits the composer with attachments and Stop/Send at narrow widths. |
| 5. Animated context window | Add the anchored detail surface, execution selection and event-driven fill/reclaim animation. | One animation per real reclaim, correct final reading, focus management, reduced motion and high-contrast behavior. |
| 6. Integration and verification | Update product docs, affected preference and journey tests, and inspect the real browser and desktop WebKit layouts. | UI type checks, unit and browser tests, desktop parity, relevant repository gates and review pass after the final change. |

## Implementation seams

- `agent-jk/ui/src/app/ContextPanel.svelte` and `OutputsPanel.svelte` own the inspector content.
- `agent-jk/ui/src/app/layout-rules.ts`, `layout.svelte.ts` and `preferences.svelte.ts` own tab selection and compatibility. The current API persists `work`, `context` and `outputs`; retaining the accepted legacy wire keys avoids a storage migration. New selection UI writes `outputs` or `work` only.
- `agent-jk/ui/src/shared/sse/context-meter.ts` parses engine estimates. The timeline store projects the latest estimate and structured compaction event for each execution across replay and live frames. `ContextMeter.svelte` displays individual execution usage in Log.
- `agent-jk/ui/src/app/App.svelte` supplies the inline model picker. `Chat.svelte` owns composer and turn interactions. Keep context window state local to the conversation and use existing theme tokens and responsive layout primitives.
- The engine and Quick Chat emit existing `agent_step` events containing the estimated prepared request size, input budget when known, and model identity. The existing structured `compaction_triggered` events provide before/after estimates. The SSE and preference contracts continue to support these events and values. Quick Chat subscribes after its initial transcript sync creates the default session.

## Delivery verification

The final desktop package was built and started successfully. The engine and daemon chat race suites passed, as did frontend type checking, 132 frontend unit tests, the focused context replay/live/reduced-motion tests, all ten model-picker tests, the real-product startup probe and WebKit window parity. The broad browser run had one composer model-picker dismissal failure, which was corrected by anchoring its menu above the entire composer and verified by the model-picker suite. Repository-wide verification stopped in daemon boot/server tests because the host exhausted its inotify instances. The desktop sidecar and WebKit startup checks passed on retry.
