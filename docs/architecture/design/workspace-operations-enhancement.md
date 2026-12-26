---
id: docs.architecture.design.workspace-operations-enhancement
title: Workspace operations enhancement
type: design
area: architecture
status: active
summary: Approved interaction reference: .review/karta-ux-concept/index.html (local review prototype, illustrative data).
tags: [reference, wards, skills, chat, session, timeline]
updated: 2026-12-19
---
# Workspace operations enhancement

Approved interaction reference: `.review/karta-ux-concept/index.html` (local review prototype, illustrative data). The existing Signature theme, responsive drawers, header panel controls, session identity, Timeline and ward boundaries are the product foundation.

## Sequential delivery slices

1. **Navigation and attention.** Add a keyboard-searchable command palette for conversations, agents and destinations. Surface running sessions and durable pinned conversations in the chat index. Surface real attention states, with a route to recovery.
2. **Session outputs.** Introduce a third Work / Context / Outputs tab. Reuse saved result cards, attachments, verified deliverable receipts and recorded sources. Offer previews, exports and navigation to the originating message.
3. **Conversation progress.** Render the current durable goal plan inline; fold completed work into a measured summary linking to the Work tab. Preserve the normal assistant answer and live narration paths.
4. **Composer control.** Expose pending steering and its delivery state; provide safe withdrawal and immediate follow-up only when the daemon can establish that the instruction was not delivered. Expose agent/skill discovery and preserve drafts according to the daemon-owned storage policy.
5. **Agent overview.** Extend the existing agent detail surface with active conversations, recent outputs, attention items, capabilities and upcoming schedules. All actions use existing navigation and agent configuration.
6. **Result actions and verification.** Reuse the native result renderer for fullscreen preview, copy, export and explicitly authorized save-to-ward where supported. Validate the responsive layout, keyboard paths, theme roles, API compatibility, replay, and failure recovery. Review the accumulated diff and run the repository verification commands.

A slice is complete when it uses real local data, is reachable from the normal workspace, and its relevant checks pass. The prototype is a visual reference; example records and simulated actions are replaced by the real product data and controls.

## Delivery evidence

The implementation uses the existing Svelte workspace, Signature token roles, drawers, local conversation database, pinned-session layout preferences and the existing immutable result renderer. The command palette searches the loaded conversation roster, agent directory, skill names and destinations. It opens the matching skill or agent overview. Outputs collects recorded messages and verified deliverable paths; citing a link does not imply the site was visited. Bounded raster and text previews use the existing local attachment endpoint; other formats retain the download path. Single-table exports produce CSV, composite cards produce JSON, and explicit ward saves publish the stored card JSON into the bound ward without overwriting a different file.

Text instructions may be withdrawn only while they remain in the queue. Send now persists the follow-up draft before withdrawal, asks the exact run to stop, and waits for confirmed idle before issuing the next turn. If the transition cannot be confirmed or the person leaves, the draft remains available for recovery. Attachment-bearing steering retains its existing delivery/recovery path. Draft updates compare daemon revisions and give the person a conflict resolution choice.

The desktop binary is built using the production packaging task. Verification of the backend and real WebKit product is subject to the host's inotify instance availability; the observed host limit prevented daemon startup during tests. Focused store, ward writer, steering and browser interaction checks are recorded in the current delivery turn.
