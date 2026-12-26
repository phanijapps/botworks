---
id: openspec.changes.refine-agent-workspace.design
title: Workspace delivery decisions
type: change
area: openspec
status: active
summary: Define evidence, layout and interaction boundaries for eight independent workspace slices.
tags: [openspec, frontend, chat]
updated: 2026-12-24
---
# Design

## Context

The desktop review used 1280 × 720. The three concepts used 1366 × 820 and illustrative data. Quick Chat already offers examples. The observed count discrepancy was on completed work. Live steering still requires a controlled fixture. Recreate these states with synthetic data and the installed brand assets, never with personal conversation captures.

## Goals / Non-Goals

Help users choose an agent, understand active work and act on results. Preserve the two-level navigation including Chats, Artifacts, Agents, Skills, Schedules, Memory, Connectors, Collapse and Settings, plus search, New chat, Quick Chat, pins, recent chats and agent histories. Keep Outputs then Log, existing shortcuts and all four window modes. Exclude new storage, analytics, title-generation calls, model changes, automatic publication and execution policy changes.

## Decisions

1. **Appearance.** Compare the [frozen reference](../../../docs/reference/botworks-reference/README.md) and [adaptive workspace deltas](../rebrand-botworks-adaptive-workspace/specs/workspace-signature-theme/spec.md) at 1440 × 920, DPR 1, bundled Inter. Preserve signed-off bounds, colors and chrome where targets conflict. Record side-by-side differences and defer incompatible defaults to a coordinated reference decision. Never edit hashes or weaken image tests. Use existing semantic roles in shared/styles/themes.ts and the matching tokens.css fallback. Follow user font and contrast settings.
2. **Layout.** At 1366 × 820 use the existing rail, resizable list and optional 318 px inspector. Target a centered 790 px maximum conversation and composer with 24–34 px desktop gutters, 16 px mobile gutters and 16 px body text at 1.6 line height. Keep the existing drawer breakpoints at 800 px and short landscape up to 1000 × 500. Long labels wrap at words or expose their full value on focus and touch. Preserve manually assigned titles. Use concise fixture titles without modifying stored prompts.
3. **Composition.** App owns panel toggles, focus restoration and cross-feature callbacks. Sidebar owns the chooser. Chat owns draft, run and response actions. Share pure turn calculations through the existing conversation-turns and delegation-groups helpers. Reuse entity-level artifact components. Keep Svelte 5 layer direction and generated client boundaries. Use existing persisted events and session state without introducing subscriptions per row.
4. **Execution evidence.** Chat currently counts turn groups and tool rows. ContextPanel counts execution cards bucketed by time. Use one per-turn summary keyed by session and turn. Count distinct root launch call IDs, attaching child execution IDs as evidence. Merge lifecycle events for each child, never count waits as launches, and count distinct tool results once. A retry with a new launch ID counts separately. Do not add group and event counts. If the only trustworthy identity is the execution ID, use confirmed distinct children consistently on both surfaces or omit an ambiguous count. A plan step is independent of a tool result. Keep historical and session totals distinct.
5. **Delivery.** Bind pending UI to session, execution and instruction identity. Use confirmed server transitions for controls, disable duplicate actions in flight, and reconcile after reconnect or a rejected withdrawal. Preserve attachment recovery and draft conflict handling. Announce meaningful changes politely, without reading each token or timer update. A received instruction is no guarantee of compliance.
6. **Result provenance.** OutputsPanel currently filters published artifacts by session. Also match the owning execution before offering an inline item. ArtifactRevision has no execution field. Use an explicit revision reference or an unambiguous single revision of the matching artifact. Keep ambiguous multi-version files in Outputs. Never use elapsed time, matching filenames or markdown paths as proof. Reuse existing restricted viewers and result card controls. Only render counts, chart values, caveats and source links backed by the answer or saved surface. Do not derive evidence ratings from tool activity.

## Risks / Trade-offs

Incomplete replay may hide a total or a preview. Keep the underlying response and log reachable and retry derivation as history loads. If attribution requires new data, leave that case in Outputs and propose a separate contract-first change. The wider chooser can collide with small windows, so constrain it to the viewport and use a full-screen narrow surface. Roll back individual presentation changes by reverting their component and token diff. No persisted data migration is involved.
