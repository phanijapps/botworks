---
id: openspec.changes.rebrand-botworks-adaptive-workspace.design
title: Rebrand botworks adaptive workspace — design
type: change
area: openspec
status: active
summary: The existing Svelte SPA is served by the product and embedded in Wails.
tags: [openspec, session, timeline, svelte]
updated: 2026-12-19
---
# Design

## Context

The existing Svelte SPA is served by the product and embedded in Wails. It has shared semantic appearance roles, daemon-owned layout preferences, a responsive application shell, per-conversation drafts and model selection, a shared timeline, Outputs and Log, and an animated context meter in the composer. The Wails shell currently opens a decorated 1400 × 840 window with minimum size 960 × 640 and owns the product process. The brand generator already supports deterministic display names, wordmarks and PNGs.

The operator has explicitly approved the rendered Botworks prototype. See [the frozen reference](../../../docs/reference/botworks-reference/README.md) for the exact HTML/CSS, icon assets, measurements and screenshots.

## Goals / Non-Goals

**Goals**

- Achieve the approved appearance with the existing working Svelte components and real persisted data in both clients.
- Make corresponding desktop and browser content geometry identical at the same logical viewport, theme, typography, content and mode.
- Give desktop windows explicit mode transitions and native controls while keeping the underlying conversation mounted.
- Maintain testable visual acceptance in every slice, with stable fixtures and independently inspectable captured evidence.

**Non-goals**

- A second UI implementation for desktop.
- A data or protocol rebrand, a new agent lifecycle, or simulated production progress.
- Public trademark clearance and OS-wide transparency requirements.

## Decisions

### 1. Freeze the approved source and render

The reference folder is the visual source of truth. Copy the actual SVG and the two PNGs through the existing brand generator. Keep the reference hash unchanged. The example CSS and geometry JSON are measurements to translate into existing semantic tokens, Svelte components and layout rules. The HTML is a reference fixture; production components continue to own real behavior.

Compare window interior geometry with the measured reference. Outer preview switcher, stage captions, and simulated desktop background are review controls. The comparable web surface uses the same chrome height, brand, navigation, spacing and shared controls. Desktop-only system controls appear in the Wails window, while the web uses genuine viewport modes and in-page controls for the same operations it supports. Browser maximize opens the workspace mode or fullscreen only when explicitly invoked. Browser pin, OS minimize, and OS close have no simulated native effects.

### 2. The exact default Workbench

All dimensions below use logical CSS pixels, at default text size. `geometry.json` includes subpixel detail and all measured colors, type, bounds, padding, and gaps; it takes precedence for otherwise unspecified details.

| Surface | Width / height | Insets / spacing |
| --- | --- | --- |
| Workbench | 1280 × 740 | 13 px shell corner radius |
| Title bar | 1280 × 45 | 5 px vertical / 10 px horizontal; 8 px gap |
| App mark | 28 × 28 | Approved SVG rendered exactly |
| Window buttons | 29 × 29 | 2 px gaps; 1 × 19 separator |
| Primary rail | 67 × 695 | 8 px vertical / 5 px horizontal; 6 px gap |
| Navigation buttons | 57 × 49 minimum | 6 px vertical; 3 px icon-label gap, 20 px icon, 10 px label |
| Session index | 205 × 695 | 16 px vertical / 11 px horizontal; 22 px heading |
| Conversation | 743 × 695 | 67.5 px header, 13 px vertical / 22 px horizontal |
| Transcript | 743 × 493.5 | 22 px vertical / 25 px horizontal; 14 px stack gap |
| User bubble | max 88% of transcript | 12 × 15 px padding; 12/12/3/12 radii; 13 px text |
| Agent identity | 29 × 29 | 8 px horizontal gap; 12 px label |
| Answer | max 65ch | 14 px, 1.65 line height |
| Result | 693 × 228.5 for fixture | 9 px radius; 9 × 13 px table cell padding; 12 px table text |
| Composer | 703 × 106 for fixture | left/right 20 px; bottom 18 px; padding 10/11/8 px; 12 px radius |
| Input | 679 × 47 minimum in fixture | 13 px text |
| Model picker | 91 × 28 in fixture | 11 px text; 5 px tool gaps |
| Context trigger | 65.08 × 29 in fixture | 4 × 7 px padding; 11 px text |
| Send | 34 × 34 | amber, 7 px radius |
| Inspector | 265 × 695 | 48 px tabs; body 14 px padding, 10 px gap |
| Output result | 236 × 154.5 in fixture | 11 px padding; 6 px gap; 9 px radius |

The precise palette is anchored by `#132c30` petrol, `#f6c84c` amber, `#f7f5ee` paper, `#e4e7dd` index, `#efeee5` inspector, `#fcfaf4` card, `#263f40` result header, `#182c30` text, `#63716c` muted, and `#d9d9ce` borders. The complete set of states and surface values is in the frozen CSS. Add or map roles in the theme registry, retaining token-only usage inside components. The approved default is light Signature. Existing dark and alternative themes share the layout geometry and retain accessible palettes. Existing typography and appearance choices remain selectable, including persisted user overrides.

Bundle the reference's exact Inter font locally. Use its measured weights, sizes, line heights and tracking. Preserve the current font preference interface, with the approved Inter configuration as the default. Review contrast and focus using actual rendered states. Any necessary accessibility adjustment that changes the approved default appearance must be documented, shown and accepted explicitly.

### 3. Responsive geometry and mode state

The reference declares its width-specific breakpoints at 1000, 800 and 460 px. Its Workbench uses 60/160/flexible/220 px tracks at 1000 px and 60/flexible at 800 px, with the rail removed at 460 px. Preserve access to hidden regions via the existing drawer and header controls. Existing user-initiated sidebar sizing remains available. Honor the 1280 default tracks, and keep measured window bounds separate from saved panel preferences. The default Workbench must open with both navigation and Outputs visible.

Use one application-level mode state in both clients. Keep the active Chat and its timeline mounted, with conversation, selected model, draft, scroll position, run, context, and inspector selection preserved. A mode switch is reversible geometry. The browser mode changes the layout inside the viewport. Wails additionally requests the actual native size and restores the prior Workbench bounds, clamped to the active monitor's available work area. User resizing in Workbench remains supported.

| Mode | Window geometry | Composition |
| --- | --- | --- |
| Focus | 560 × 680 | 45 px chrome; conversation only; 12 × 18 header padding; 18 × 22 transcript padding; same composer |
| Pocket | 450 × 104 | 30 px chrome; 74 px prompt region; 12 × 14 padding; 38 px mark; send and expand |
| Monitor | 390 × 210 | 45 px chrome; current agent, real progress or unknown-progress state, Stop and Open workspace |
| Workbench | 1280 × 740 | Complete approved shell |

Use the prototype's 350 ms ease-out for in-page window mode transitions. Reduced motion changes immediately. Native resize behavior may settle directly into target bounds where smooth resizing is unavailable. The workspace never loses state while the OS negotiates geometry.

### 4. Native window ownership and controls

Use the existing Wails v3 native shell, with frameless chrome enabled. Verify its installed APIs for drag regions, sizing, pinning, minimize/maximize and restore, and keyboard controls through the shared platform adapter. The native frame remains draggable and resizable in user-resizable modes. Screen work-area clamping, multiple displays, OS scale and reduced motion are tested.

Desktop owns pin state and actual window bounds. The browser receives shared mode behavior and native-independent controls. Keep the existing primary-window daemon lifecycle explicit. Pocket, Focus and Monitor use the same primary window; a floating result is an optional child window identified by an existing result/session reference and can close independently. The child consumes the same authorized local backend, has no independent daemon lifetime, and returns to the generating conversation. The browser floating result is an in-page panel using the same renderer.

Monitor uses existing live run identity and progress evidence. When no measurable progress exists, display the current activity and unknown progress without inventing a percentage. Stop calls the current exact-run cancellation behavior. The user controls pinning and mode expansion; events from a completed or scheduled agent can update the monitor without forcing focus or changing the window shape.

### 5. Visual acceptance and evidence

Establish a deterministic fixture with the exact approved conversation, result, palette, model and context examples from the reference. Feed it through the actual app to expose layout regressions. The visual fixture uses fixed dimensions and fonts, while regular integration tests prove production behavior with other data.

For each slice, produce same-browser reference/current/difference images for unchanged claimed regions. Use matching logical dimensions, font, theme, DPR, fixture data and interaction state. Compare raw computed geometry within 1 CSS px of the reference except fractional pixel edges. Compare solid semantic fills to exact approved sRGB values. At 1× scaling, target no more than 0.5% differing interior pixels after masking only recorded engine-specific antialias edges and genuinely dynamic values. Never mask spacing, controls, borders, type geometry or missing UI. The first implementation capture may differ; fix the UI against the frozen target. Every residual visual delta must be enumerated with a screenshot and individually accepted. The threshold is a regression check, not permission to drift.

Capture the browser and native WebKit interiors at the same logical sizes. Compare WebKit against a WebKit render of the frozen fixture to allow platform glyph rasterization. Inspect the actual running desktop window for OS-specific sizing, resize and title controls. Verify screenshot parity before moving to the next slice. Keep captured artifacts reviewable under the change record. Do not replace the approved reference to make tests pass.

Also check first-launch, empty/result-rich, live run, inspector, context expanded, attachments, long content, failed model connection, focus keyboard paths, alternate themes, high contrast and reduced motion. Reference-only simulated content and preview controls are excluded from the production surface. Keep the existing product workflows reachable and verify no clipping or overlapping controls at narrow viewport widths.

## Risks / Trade-offs

- Saved explicit layout and theme preferences can differ from the approved default. Preserve their values; use the approved preset for a new installation and for deterministic reference review. Provide a defined way to restore the approved defaults.
- The old theme geometry, CSS tokens and desktop minimum sizes differ from the approved reference. Change the shared layout and resize policy in one coherent slice with corresponding unit and visual tests.
- Chromium and WebKit may rasterize fonts and shadows differently. Compare within the same engine and inspect geometry and actual screenshots across engines.
- Desktop window-manager restrictions can change native decorations or sizing, especially on multiple displays. Keep supported window controls reliable and provide safe fallbacks. Linux KDE is the initial native acceptance target; other supported platforms require their own evidence before claiming parity.
- Mode changes could remount chat or duplicate streams. Treat mode as presentation state, reuse the current session store, and prove that drafts, scroll, context and active runs survive each transition.
- Theme/brand generator changes must preserve compatibility names and local data; use the existing manifest workflow and validate generated resources.

## Migration Plan

Apply the Botworks source manifest and assets through the existing rebrand command. Retain storage paths, package and executable compatibility and saved preferences. Ship the shared Workbench in desktop and browser, then deliver native modes and result windows in sequential slices. Persist only the preferences needed through the existing ownership boundaries; if new daemon-owned fields are necessary, define them contract-first. Rollback by restoring the previous brand inputs and application build, retaining all existing user data.
