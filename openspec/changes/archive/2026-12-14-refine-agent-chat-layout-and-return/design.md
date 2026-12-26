---
id: openspec.changes.archive.2026-12-14-refine-agent-chat-layout-and-return.design
title: Refine agent chat layout and return — design
type: change
area: openspec
status: archived
summary: This is an Operate-mode refinement of the existing desktop workspace.
tags: [openspec, memory, wards, chat]
updated: 2026-12-19
---
# Design

## Context

This is an Operate-mode refinement of the existing desktop workspace. The transcript and composer are the primary path. In an empty agent chat, the Run details button was disabled and the identity row was inside the transcript. The welcome heading was 255 px above the center of the transcript at 1440 × 900 and 95 px above at 900 × 640. At the narrower size it also shifted 18 px right. The transcript starts its grid rows at the top, so centering within the current empty block cannot center it within the transcript.

## Goals / Non-Goals

**Goals:** Give the empty chat a clear starting point, make agent context easy to find without occupying transcript space, and preserve the exact conversation when editing its agent.

**Non-Goals:** A global desktop status bar, new model selection controls, runtime analysis removal, or changes to Quick Chat and unassigned research layout.

## Decisions

### Agent-chat status bar

- Use a quiet row below the composer, inside the center workspace and outside transcript scrolling. Align it to the composer gutters and use existing theme, font, control, and focus tokens. Use a single separator, no new cards or status pills. At short heights the transcript remains the scroll surface.
- Start with the recorded `$handle` and confirmed ward. Keep Configure at the trailing edge. Use secondary text for an explicitly known model preference or memory setting only when it adds information. The existing header remains the model picker. Keep long details available through a keyboard-accessible disclosure if the bar needs to shorten, then let it wrap when necessary. Never crop the Configure action.
- Label a configured model pin as a pin and a per-chat override as an override when shown. A last-run model is historical and stays with its run data. Avoid inferring Alaya availability from a general agent label. Show an explicit memory preference only when known, and omit it when unavailable. Use the session's ward for live chat context, including a chat whose agent definition has since changed.
- For an unavailable or retired agent, preserve the recorded handle as read-only context. Offer Configure only for an agent that can be edited. Use the existing transcript warning for failures, and keep the existing live announcements for work. The status bar is ordinary text and actions in reading order.

### Empty transcript and run details

- Center the welcome group in the available transcript area between the workspace header or notices and the composer. Center both axes within the visible chat pane, including when a sidebar opens. On short windows and large text, allow the heading to wrap and the transcript to scroll without covering the composer.
- Show the welcome group only for a loaded, writable, empty dedicated agent chat with no pending submission or active run. Loading, missing setup, and read-only states use their own guidance. Opening a populated chat or sending the first message keeps transcript alignment and scroll-follow behavior.
- Treat Run Analysis as the existing Run details chip and popover. Omit it for dedicated agent chats, using the session's recorded agent assignment so a missing definition cannot bring it back. Keep unassigned research's existing Run details and preserve alerts, Work history, telemetry, and stored records for agent chats.
- No backend deletion is required for this change. The pre-run analyst has already been retired. The original intent also drives research continuation. Goal plan, progress, and execution telemetry support the existing state contract and run behavior. The Run details UI can be omitted without removing published fields, old records, or any engine code.

### Configure return

- App routing owns the origin and stores the session ID in a chat-scoped editor route. The editor advertises Back to chat when opened from that route. Back, Cancel, and a successful save return to the original session even if the same agent has several chats. Browser Back and Forward work without adding duplicate history entries. Reloading the editor preserves a valid route back.
- Directory-origin edits keep their directory return behavior. Confirm discarding dirty changes on explicit Back or Cancel. A failed save keeps the editor and form data in place. Prevent duplicate saves and ignore late results once the editor context has changed. A removed origin or agent produces an actionable message with a safe fallback.
- Restore the draft, conversation identity, per-chat model override, and reasonable transcript position. Focus the Configure trigger after return when it exists, with the composer or heading as fallback. Restore follow mode for readers at the end, and keep earlier readers anchored as the transcript updates. Refresh the agent definition after save. An active run retains its admitted configuration and the editor does not start a new run.

## Risks / Trade-offs

Test the minimum Wails window, narrow browser, high zoom, and light and dark themes with long agent names and model IDs. Keep accents restrained and verify the status bar does not obstruct the composer, the dollar-command chooser, Stop, scrolling, or right-panel resizing.
