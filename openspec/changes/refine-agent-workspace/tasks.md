---
id: openspec.changes.refine-agent-workspace.tasks
title: Workspace refinement backlog
type: change
area: openspec
status: active
summary: Eight deliverable slices with dependencies, implementation tasks and acceptance checks.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Tasks

Each numbered group is a separately deliverable backlog slice. Start 1 and 5 independently. For each slice update [product guidance](../../../docs/product/product.md), attach before and after captures using synthetic data, and run `task check:frontend`, `task test:frontend` and `task docs:check`. Apply the repository review and verification gates before merging. Paths below are relative to `agent-jk/ui`. Use [design decisions](design.md) for evidence rules and visual targets.

## 1. Reading layout and navigation invariants

Start here · [Acceptance scenarios](specs/conversation-workspace/spec.md)

- [ ] 1.1 Capture synthetic Quick Chat, running research and completed reply fixtures in Workbench. Compare 1440 × 920 to the frozen reference and record any conflicting measurements before changing defaults.
- [ ] 1.2 Apply the reading measure and gutters in design decision 2 through semantic tokens. Verify 1280 × 720 with both panels, 1366 × 820 without Log and 390 × 844 with drawers have no horizontal page overflow.
- [ ] 1.3 Keep all rail destinations, sidebar groups, active highlights, saved widths and window modes. Extend workspace-panels and mobile-workspace tests to resize, collapse and restore with a draft and selected model intact.
- [ ] 1.4 Document the reading layout and drawer behavior in product guidance. Run workspace-themes with light, dark and high contrast plus keyboard focus checks and compare the same turn before and after theme switching.

## 2. Agent status and New chat chooser

After 1 · [Acceptance scenarios](specs/agent-chat-launch/spec.md)

- [ ] 2.1 In Sidebar replace repeated idle Available copy with stable token-based initial avatars. Test active, current and unavailable rows with accessible labels and verify hover, touch and keyboard plus actions never shift the name.
- [ ] 2.2 Keep New chat in place and anchor a 360 px target popover outside the list clipping area. Verify eight agents, a 212 px sidebar, long names, scrolling and a 390 px full-screen chooser without offscreen actions.
- [ ] 2.3 Filter eligible rows locally by case-insensitive display name or identifier. Show a short description when available, a clear-search action for zero matches and a general chat choice. Test keyboard selection creates one unsent chat, while Escape restores focus and preserves a draft.
- [ ] 2.4 Update Chats guidance and agent-chats tests. Verify history expansion, companion exclusions, launch failure and retry, plus touch and keyboard use without relying on color.

## 3. Quick Chat and agent starters

After 1 · [Acceptance scenarios](specs/conversation-workspace/spec.md)

- [ ] 3.1 Restyle the three existing Quick Chat actions as equal-width 12 px radius examples with an icon, title and short explanation. Verify they stack on narrow screens and remain reachable at 375 × 600.
- [ ] 3.2 Populate starters only from supported agent capabilities or supplied metadata. Test an agent without examples retains its welcome and no hardcoded agent names or fabricated capabilities appear.
- [ ] 3.3 Route selection through the existing draft editor. In agent-chat-workspace and chat-streaming tests assert focus, editable text, zero submissions and no replacement of restored drafts, attachments or an existing transcript.
- [ ] 3.4 Document the difference between selecting a starter and sending. Check the guide against first use with no connected model and ensure the connection flow stays accessible.

## 4. Bottom composer and controls

After 1 · [Acceptance scenarios](specs/conversation-workspace/spec.md)

- [ ] 4.1 Group attachment, Agent and Skill on the left and model, context and Send on the right in Chat. Target an 18 px radius, subtle role-based border and focus treatment. Verify focus remains visible in high contrast.
- [ ] 4.2 Keep the input bottom anchored with bounded multiline growth. Test paste, attachments, long model names, selection overrides and slash and dollar suggestions at 375 × 600 and 1280 × 720 without covering Send.
- [ ] 4.3 Preserve keyboard submission, IME composition, empty and pending states. Test Enter during composition sends nothing, repeated activation sends once and an unavailable action has a readable explanation.
- [ ] 4.4 Update composer guidance and extend chat-attachments and chat-streaming coverage for the five-color border, pause, reduced motion and static reopening. Confirm the context meter and model picker remain operable in Focus.

## 5. Consistent transcript and Log counts

Independent of visual work · [Acceptance scenarios](specs/run-inspection/spec.md)

- [ ] 5.1 Reproduce the discrepancy with a synthetic turn containing eleven tool results, two launches to one reviewer and duplicate lifecycle events. Assert the fixture distinguishes launch, agent and session counts before changing rendering.
- [ ] 5.2 Derive the shared turn summary per design decision 4. Unit test repeated launches, failed children, wait calls, partial histories, missing identities and duplicate results without counting child lifecycle events as launches.
- [ ] 5.3 Replace independent Chat and ContextPanel totals. Test View log on the first of two turns selects that turn and both surfaces report 11 tool steps and 2 delegations after replay and pagination.
- [ ] 5.4 Document the counting units and unavailable state. Extend workspace-panels coverage to distinguish plan progress and session totals from tool counts and verify singular labels for a single launch.

## 6. Live progress and readable Log

After 1 and 5 · [Acceptance scenarios](specs/run-inspection/spec.md)

- [ ] 6.1 Render the current recorded plan step and an accessible completed fraction above the composer. Verify three completed of five with step four active gives 60 percent completion and an unplanned run shows Working without a denominator.
- [ ] 6.2 In ContextPanel retain Outputs then Log and render an ordered checklist with text equivalents. Exercise a changed plan, cancellation, failure and reconnect in workspace-panels tests without stale progress or false success.
- [ ] 6.3 Give each delegated agent a full-width name, expandable brief and separate recorded status and metrics. Verify Adversarial Reviewer fits at 318 px and technical details, token usage and previous turns are keyboard accessible.
- [ ] 6.4 Document the relationship between the summary and Log. Check narrow drawers and Monitor against the same recorded run, preserving existing mode-specific controls and a single active stream.

## 7. Steering and recovery

After 4 and 6 · [Acceptance scenarios](specs/run-steering/spec.md)

- [ ] 7.1 Use Queue instruction only for confirmed steerable work. Keep Stop run visible only when cancellable and separate from motion controls. Test ordinary Quick Chat, connecting, running and terminal transitions in steering.spec.ts.
- [ ] 7.2 Show queued text above the composer with a labeled status and Withdraw only for eligible items. Test a successful withdrawal keeps the run active and a failed attempt reconciles without losing the instruction.
- [ ] 7.3 Track instruction identity across replay and a delivery versus withdrawal race. Verify receipt is announced once, attachment restrictions hold and no receipt claims the agent followed the instruction.
- [ ] 7.4 Update steering guidance and test stop-to-draft recovery, newer edits, conflicting revisions, session switches and a replacement run. Verify no automatic resend and no cancellation of a successor execution.

## 8. Answer review and published results

After 1 and 4 · [Acceptance scenarios](specs/conversation-review/spec.md)

- [ ] 8.1 Reuse saved answer content and completion state for the review header. Verify text-only Outputs returns to the latest saved answer, a failed run stays failed and no chart, score or file claim appears without evidence.
- [ ] 8.2 Match publications as specified in design decision 6. Extend artifacts tests for same-session different runs, ambiguous revisions, disabled publication, replay and pagination. Assert exactly one attributable preview and no cross-turn leakage.
- [ ] 8.3 Reuse ArtifactCard and existing viewer policy for filename, revision, preview and Open. Test the selected immutable revision in browser and desktop, unavailable preview fallback, and unchanged access restrictions including guest sharing.
- [ ] 8.4 Count only resolved distinct citations for the answer. Test Review sources with zero, duplicate and five valid links. Verify Request changes focuses the composer without overwriting a draft or triggering execution.
- [ ] 8.5 Document text-only and published outcomes. Verify existing saved card export, Read aloud, Copy, scheduling, Outputs versions and mobile return to the originating response in the relevant browser suites.
