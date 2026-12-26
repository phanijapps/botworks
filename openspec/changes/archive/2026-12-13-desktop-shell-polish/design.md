---
id: openspec.changes.archive.2026-12-13-desktop-shell-polish.design
title: Desktop shell polish — design
type: change
area: openspec
status: archived
summary: desktop/main.go creates a decorated Wails window at 1440 × 900, sets a 1024 × 700 minimum and calls window.Maximise() before showing the startup page.
tags: [openspec, memory, chat, contract]
updated: 2026-12-14
---
# Design

## Context

`desktop/main.go` creates a decorated Wails window at 1440 × 900, sets a 1024 × 700 minimum and calls `window.Maximise()` before showing the startup page. The web workspace already reflows from its measured viewport. The right panel docks at 1280 CSS px and opens as a drawer below that threshold. A 1280 × 800 outer window can therefore start with a narrower content area.

`shared/styles/tokens.css` defines shared font, spacing and radius roles. `shared/styles/themes.ts` supplies palette values and `base.css` supplies shared control rules. Some Svelte screens still set their own sizes, spacing and states. The appearance store applies the theme and scheme and uses the daemon-owned UI preferences document for persistence.

## Goals and scope

Polish the current navigation, workspace panels, dialogs and common controls. Preserve the sidecar lifecycle, Wails bindings, routes, desktop shortcuts, and existing flows for Chats, Agents, Schedules and Memory. Retain the palette registry so new themes can continue to use the same roles.

## Decisions

### Native window owns the chrome

Set initial Wails bounds to 1280 × 800 logical pixels with a 960 × 640 minimum. Remove the startup maximize command. Use platform centering where supported and respect the work area, DPI and window manager placement. Keep the decorated Wails frame through startup, failure and `SetURL`. The Svelte workspace header carries conversation and view actions. The OS supplies window controls and drag behavior.

The Svelte shell continues to respond to the measured webview width and height. At the desktop minimum, it uses existing collapse and drawer paths where panels compete for space. Its resize calculations preserve the conversation's usable width and the user's preferred panel widths across size changes.

### Store font and size with Appearance

Add optional `font_family` and `font_size` fields to Appearance in `contracts/openapi.yaml`, then regenerate clients before updating `daemon/uiprefs` and Svelte. Use the same settings for the browser and webview. Resolve an absent family to Inter and an absent size to Default. Preserve unknown valid font family slugs on unrelated saves. An explicit selection or Reset appearance replaces the stored value.

Use Small, Default, Large and Extra large presets with nominal 13, 14, 16 and 18 CSS px control text. Apply the size through the shared typography roles, including monospace, while leaving the browser's root size, window breakpoints and control minimum targets in place. Controls can grow or wrap as needed. This keeps font size independent of theme, window zoom and panel width preferences.

### Store and expose each UI preference section independently

The existing store uses YAML for both sections and JSON on the wire. Continue using those formats.

| Section | Daemon-owned file | JSON API |
|---|---|---|
| Appearance | `~/.zbot/ui/appearance.yaml` | `GET/PUT /api/ui/preferences/appearance` |
| Layout | `~/.zbot/ui/layout.yaml` | `GET/PUT /api/ui/preferences/layout` |

Expose each with a typed request and response. Keep the existing aggregate `GET/PUT /api/ui/preferences` for compatibility. Svelte saves Appearance and Layout independently and scopes Reset appearance to the Appearance endpoint. Only the daemon accesses the files.

Reuse the global epoch reservation counter under `~/.zbot/ui/` and track the last accepted write order per section. Compare epoch and sequence only within the section being changed. Use atomic replacement for each section file. An aggregate write validates both sections before applying either and preserves recoverability across partial filesystem failures so a read after recovery sees a complete aggregate update. Preserve new Appearance font values when older aggregate clients omit those fields.

Keep a closed client registry for `inter`, `system-ui`, `plus-jakarta-sans`, `ibm-plex-sans` and `geist`. Apply the family to the document root independently of the scheme and palette. Use the requested System UI stack, `-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif`, as the platform option and as the fallback after each packaged family. Keep monospace independent with `--ds-font-mono`.

Package same-origin WOFF2 files with their license notices. Load the selected face as needed. Keep system fallbacks available during loading and for uncovered scripts. Apply `-webkit-font-smoothing: antialiased`, `-moz-osx-font-smoothing: grayscale` and `text-rendering: optimizeLegibility` to workspace text where the engine honors them. Check actual font resolution since shaping and hinting differ by platform.

### One set of shared roles

Extend `tokens.css` as the central stylesheet for semantic typography, spacing, radii, control heights, focus rings and transition timing. Keep theme palette values in the existing registry and consume their roles from the stylesheet. Use `base.css` for common form, button and focus-visible rules. Keep component styles for local layout and semantics.

| Role | Default size and treatment |
|---|---|
| View and dialog headings | 28 px and 20 px, 600–650 weight, tight tracking and line height |
| Section headings and controls | 14 px, 600 weight for headings and 500 for control labels |
| Sidebar labels and metadata | 13 px navigation and 12 px captions, with comfortable line heights |
| Conversation and code | 15 px conversation text with readable line height, 13 px monospace for code and YAML |
| Spacing | 4 px increments with 8, 16 and 24 px as common gaps and insets |
| Controls | 32 px compact and 36–40 px standard minimum heights, with aligned icons and room to wrap |
| States | Subtle hover backgrounds with 120–150 ms ease, persistent selected surfaces or indicators, and a contrasting focus-visible ring |

Use Hermes and Discord as references for state clarity. A hovered row stays easy to distinguish from a selected row. Use theme-selected tint, an indicator or a higher-contrast surface where appropriate. Style focus through `:focus-visible` and preserve the browser's focus cues for text entry and assistive input. Reserve space for selection markers so changing states keeps labels and icons aligned.

Use existing native scroll containers. Apply subtle themed scrollbars while preserving OS behavior, forced colors and scrollbar usability. At larger text sizes, use minimum sizes and wrapping to avoid cutting off labels. Keep intentional scrolling inside long lists, code and dialog contents. Check actual pointer targets for the New agent dialog because focus alone did not detect the previous WebKit clipping bug.

## Risks and trade-offs

- Window managers may place windows differently. Check the real Wails binary with decorations enabled and scaled displays, then record platform-specific results.
- Wider font metrics can change text wrapping and dialog height. Exercise every family at default and minimum desktop bounds, with long agent names, localized or non-Latin text and a populated YAML preview.
- Font files add to the embedded binary. Measure total font assets separately and check that first paint does not fetch all families.
- The existing aggregate endpoint accepts full documents. Verify that its compatibility path preserves the outcome of section edits and rejects overlapping stale writes. Deploy the embedded UI and daemon together so the client can use the new section endpoints.

## Migration plan

On first startup, migrate valid `~/.zbot/config/ui.yaml` sections and the ordering baseline from `~/.zbot/config/ui.epoch` before serving preferences. Leave the legacy files intact. Make the migration retryable and respect newer section files so restarting after any interrupted write never replaces a user's committed settings. If the legacy source is invalid, preserve it and surface the existing preferences error. Update the repository constitution and package documentation to describe the new path during implementation. A rollback to the previous daemon reads the retained legacy preferences as of migration. Edits made after migration remain available to the new daemon in `~/.zbot/ui/`.
