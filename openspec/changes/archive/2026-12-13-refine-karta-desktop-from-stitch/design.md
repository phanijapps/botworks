---
id: openspec.changes.archive.2026-12-13-refine-karta-desktop-from-stitch.design
title: Refine karta desktop from stitch — design
type: change
area: openspec
status: archived
summary: Reviewed stitchkartadesktopvisualrefresh.zip through Impeccable’s Operate and critique lenses.
tags: [openspec, memory, wards, skills]
updated: 2026-12-14
---
# Stitch export analysis and design

## Context

Reviewed `stitch_karta_desktop_visual_refresh.zip` through Impeccable’s Operate and critique lenses. The review compares rendered desktop HTML with Karta’s Playwright references and checks the relevant Svelte flows. The seven full-size PNGs match the original Karta screenshots pixel for pixel. The eighth image is a composer crop. The ten HTML mockups contain the redesign.

Rendered the ten mockups in Chromium at 1440 × 900 or their compact target, and rendered the full definition step at both sizes. At 960 × 640 the definition footer’s Create agent button began at y=687 in the full mockup and y=698 in the dedicated compact mockup. Both documents scrolled to 1024 px. Karta’s existing compact reference already keeps the footer in view. Preserve that behavior as the form changes. Impeccable’s static scan repeatedly flagged narrow type hierarchy and flagged nested cards in Memory. These are review leads. The rendered comparison shows that the tightest text hierarchies are in chat metadata, schedule outcomes, and the directory.

## Screen decisions

| Stitch mockup | Direction for Karta | Evidence and limits |
| --- | --- | --- |
| Chat with Work inspector, dark and light | Carry forward the scan order of outcome and available metrics, turn steps, delegations, and per-execution detail. Give conversation text and the composer a stable shared width. | The export is close to the existing layout. Stronger type contrast and fewer repeated borders matter more than new panel geometry. Keep the existing unified New chat picker, independent Quick Chat, and Work/Context tabs. Use actual timeline data and configured shortcuts. |
| Agents directory | Use one quiet list with a stronger agent name, readable purpose, restrained supporting metadata, and aligned actions. Keep Create agent prominent and Ward locations secondary. | The three overview tiles compete with the directory and imply cross-domain health. Leave them out. Keep Chat eligibility grounded in the ward-agent roster. |
| New Agent, ward | Use visibly distinct default and custom location choices with the resolved path close to the selection. Keep the ward name and final destination together. | The mockup shows a macOS Application Support path. Use Karta’s configured default and keep the shared absolute-path field for a custom location. |
| New Agent, definition and compact | Keep the sparkle action beside Goal and group the editable instructions below it. Use side-by-side fields only where labels and inputs have room. | Extend the existing scrollable dialog body and pinned footer. Restore the existing Alaya option, failure feedback, and advanced/YAML and prompt previews where the comps omit them. |
| Schedules | Align name and cadence, next run, last outcome, and actions. Fall back to labeled rows on narrower windows. | The export replaces ambiguous row metadata with an explicit column order. Use current schedule and history data. The mockup’s Run now button has no matching action in the current Schedules screen. |
| Memory Connections | Keep the selected entity, relationships, and related records together. Use a companion graph on wide windows and a stacked layout when narrow. | The current graph already has useful detail and links. Flatten the export’s nested cards, keep the record list independently readable, and use only supported filters and graph controls. |
| Skills and Add Provider | Apply shared row and form rhythm. Give selected skill detail and its body clear hierarchy. Group credential options with relevant fields and feedback. | Preserve Installed/Browse and current skill actions. Keep provider field semantics, existing credential modes, and keyring handling. |

## Decisions

- **Use the current shell and components.** The export supplies composition ideas. Implement them with Karta’s Svelte components, icon set, shared modal, and layout rules. Keep the current drawer and docking thresholds at 768 px for navigation and 1280 px for the inspector, along with user-controlled panel sizes. Keep desktop chrome native. The HTML’s CDN resources, icon font, OS-specific shortcut, and sample data are reference material.
- **Refine Warm Paper through semantic tokens.** Keep the existing theme identifier, scheme selection, font preferences, and theme registry. Evaluate the export’s warmer light surfaces and stronger dark accent in the Warm Paper theme. Use shared text, surface, border, state, and focus roles across all themes. Reserve stronger tint for the primary action or current selection. Use weight, spacing, and value contrast to separate title, body, and metadata. Verify resulting contrast in the rendered UI before settling on values.
- **Keep room for the work.** Use a restrained reading measure for prose and let tables and code manage their own overflow. Keep the composer available when its transcript scrolls. Reuse the docked Work panel and drawer, with keyboard focus returning to the invoking control. Keep the New Agent footer outside the scrollable body and default to a single-column form when the compact layout needs it.
- **Use existing data and actions.** The visual work fits the existing HTTP/SSE contract. Ward creation, relocation, instructions, daily history, and Alaya semantics follow the current flows. Preserve local provider credential handling and skills operations.

## Spacing and model picker parity

Share the chat’s leading inset between the title, transcript, and composer. Leave room for the sidebar toggle and allow the trailing edge to tighten as the conversation column shrinks. Use 24 px outer gutters for compact desktop workspace pages and retain the narrow browser inset.

The header model picker uses a select-only combobox and a grouped listbox styled by Karta. Its closed trigger, open menu, selection, and focus states use the same tokens across engines. Keep the provider-qualified value, catalog refresh, and existing loading, empty, and unavailable states.

## Risks and checks

- Dense screens can look clean with short fixture names. Exercise long titles, paths, graph labels and related records, missing metrics, and light and dark text. Check hover, selected, disabled, and focus-visible states without requiring color alone.
- Tighter desktop composition can hide controls at window minimum or with larger text. Check 1440 × 900 and a 960 × 640 native window, the existing panel breakpoints, and a narrower browser. Test keyboard traversal through the full wizard and inspector drawer.
- Static mocks skip empty, pending, unavailable, and failed states. Use existing fixture flows and live-state coverage for chat runs, draft generation, and the supporting screens.

There is no data migration. Each implementation slice can be reverted without changing saved settings or workspace data.
