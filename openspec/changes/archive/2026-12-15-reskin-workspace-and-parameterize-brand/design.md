---
id: openspec.changes.archive.2026-12-15-reskin-workspace-and-parameterize-brand.design
title: Reskin workspace and parameterize brand — design
type: change
area: openspec
status: archived
summary: The Wails window loads the same Svelte frontend served to browsers.
tags: [openspec, chat, session, timeline]
updated: 2026-12-19
---
# Design

## Context

The Wails window loads the same Svelte frontend served to browsers. The workspace already owns panel sizing, model selection, route restoration, and the Work and Context views. Its theme registry maps accent and neutral ramps to shared semantic tokens. Today those ramps cannot express the approved dark navigation and warm light conversation in the same theme without giving the regions their own roles.

## Goals

- Match the approved composition at its 1400 × 870 reference viewport. Apply the same visual language to all current workspace destinations.
- Keep real controls and their existing keyboard, routing, persistence, and data behavior.
- Make future visual themes and public product names configurable without scattered edits.

## Visual contract

[Approved image](mockup/approved-reference.png) controls composition and visual treatment. The functional captures show how existing controls fit into that composition and use the actual renderer with fixtures.

| Region | Reference treatment |
| --- | --- |
| Navigation | Compact 82 px green-black destination rail `#111F23`. Labels below icons, a light solid fill for the selected destination, and Settings at the bottom. |
| Chat index | Approximately 214 px of adjacent green-black surface `#192C30`. Chats heading, New chat and its chooser, Quick Chat, and nested agent conversations. Selected conversation uses a full-row fill with no stripe. |
| Header | A full-width green-black workspace band carries the product name above the navigation, conversation, and inspector. Beneath it, use a shared baseline for the sidebar toggle, conversation title, current model picker, conversation actions, and Work toggle. Native window chrome stays above the workspace in desktop only. |
| Conversation | Warm paper `#F8F3E6` with dark ink `#172323`. Written answer first, followed by its saved result. A compact bordered composer stays at the foot of the conversation, with existing model and agent status visible where applicable. |
| Result | Brighter paper `#FFFAF0`, a full-width ultramarine `#2238A5` header, and a serif display heading when the input supplies a lead summary. Use tabular numbers and an open, ruled table. Keep sources expandable. |
| Work | A warm inset panel `#EAE4D3`, about 255 px in the approved reference, with Work and Context tabs. Keep the actual run status, counts, timeline, review details, and per-execution breakdown when available. |

Use the reference widths as visual defaults at the reference viewport. Use the existing sizing store and responsive layout for saved widths, narrow windows, docking and resizing. The default chat index and Work widths are 214 px and 255 px. The layout preference range accepts 255–560 px for Work and preserves previously saved values. Tune the widths against long model names, larger type, and the center reading floor. Retain real native controls on each platform and use the page header in the browser. Desktop opens at 1400 × 840 where the display permits, with the existing work-area cap and minimum size. The illustrated desktop search affordance is outside this change unless it maps to an existing search command.

The functional mockup retains current widths and native-app header differences. The production comparison must explicitly reconcile these with the reference rather than treating the mockup's remaining spacing and typography differences as accepted.

## Interaction contract

- Place the existing accessible model picker in the conversation toolbar. Keep one picker for that job and mirror the effective model in the existing agent status where present. Quick Chat uses its current model selection. An agent's pin wins under current rules until a supported override is chosen for that session. Preserve loading, empty, unavailable, unknown model, and long-label states.
- New chat opens the existing chooser. Only an explicit choice starts a session, and choosing an agent group continues to open its chat history. Preserve the unassigned path and Quick Chat.
- Keep send, stop, pending, streamed, interrupted, completed, and error states. Stop availability stays derived from the current active execution. Keep composer keyboard and focus behavior, settings return path, and current conversation actions.
- Work opens through the existing toggle and per-turn action. Keep tabs, resize and keyboard interactions, focus recovery, and narrow drawers. Never infer review approval or evidence status from decoration.
- Render the written answer before the result in document order. Render prominence only from the blocks present in the saved payload. A comparison gets its available headings and values, a single image stays an image, and a gallery keeps its navigation. Keep captions, sources, full-size images, refusal fallback, reload, and old-card replay.

## Theme design

Represent the signature theme in the shared registry, with semantic roles for navigation, chat index, conversation, composer, result header, result body, inspector, and selected state. Theme authors supply roles centrally. Components consume the roles through tokens. Both schemes share geometry and behavior. Compose the dark scheme explicitly with dark reading surfaces and an accessible result accent. Existing themes map to compatible defaults for the new roles and keep their stored IDs. Use the signature theme when no preference exists and preserve explicit selections. Verify first paint, keyboard focus, text and control contrast, high contrast, and the supported user font and size options.

## One-command rebrand

Provide `task brand:apply -- --manifest path/to/brand.json`. The manifest owns the display name, short name, description, accessible wordmark label and source icon assets. The committed manifest initially carries Karta. Validation covers required fields, reserved and unsafe text, expected image formats, and valid asset paths. A check mode compares expected outputs without writing them.

Generate the owned web and desktop outputs from the same inputs. Cover the visible wordmark and its initials, accessible names, window and initial loading titles, web titles and metadata, manifest and icons, and display names and icons in the shipped desktop packaging targets. Current user-facing CLI banners and help text that describe the product use generated presentation copy. Use a per-consumer generated resource where package boundaries require it. Escape for each target format and use a declared output inventory rather than global string replacement. Rebrand-only builds retain stable executable names, app identifiers, data folders, installed app update identity, preference schema, provider credentials, routes and protocol IDs.

Validate and stage every output before replacing repository files. A rejected input leaves the worktree unchanged and an interrupted write reports failure with recovery or rollback. Identical input produces identical output. CI checks regeneration drift and runs a second test brand through web and desktop outputs. Check serialized and accessibility-visible output for stale branding, with explicit compatibility exceptions.

## Risks and verification

- The functional mockup runs current Svelte assets with isolated fixture responses. Settings and other routes remain reachable, but the fixture server implements only the demonstrated operations. Full behavior parity is an implementation gate against the real product.
- The reference has a compact inspector. Verify large fonts, 960 px desktop width and narrower browser widths for safe drawer fallback and no clipped controls.
- Test the model dropdown, agent chooser, active/terminal composer states, cards, and cross-route appearance on Chromium and Wails WebKit. At the reference width, compare matching content and interface regions against the approved image with native chrome differences explicitly recorded.
