---
id: openspec.changes.archive.2026-12-13-align-chat-agent-selector.design
title: Align chat agent selector — design
type: change
area: openspec
status: archived
summary: Sidebar.svelte puts the native agent select and New chat button in a flex row with centered items.
tags: [openspec, chat, svelte, wails]
updated: 2026-12-14
---
# Design

## Context

`Sidebar.svelte` puts the native agent select and New chat button in a flex row with centered items. The select inherits a 36 px minimum height from `base.css` and uses `appearance: auto`, so the browser can size its native widget above that minimum.

The same embedded build and fixture yielded the following at 1280 × 800, device scale 1, Inter 13 px, and seven options.

| Closed selector | Google Chrome | WebKitGTK |
| --- | ---: | ---: |
| Current native appearance | 36 px | 44 px |
| With `appearance: none` alone | 37.5 px | 37.5 px |
| With native appearance disabled and the 36 px height token | 36 px | 36 px |

The flex row was 226 px wide in both engines. The selector width varied by less than one pixel. The native appearance accounts for the height difference.

Opening the options in the actual Wails window and in headed Chrome also produced different native menus at 1280 × 800. In the seven-option fixture, the highlighted option was 135 × 25 px in Wails and 147 × 24 px in Chrome. The menus used each client's default color scheme. Menu geometry is independent of the closed selector's control height.

## Goals

Match the closed selector, New chat button, and row geometry across Chrome and the Linux Wails client. Preserve keyboard and pointer selection.

## Decisions

Scope the CSS to the Chats action row. Style the closed select with the standard control-height token, explicit line height and padding, and a theme-aware chevron. Give New chat the same control height. Use the design system focus color as an underline for keyboard focus and allow a long selected name to truncate within the available width.

Use a neutral fill and stronger label weight for selected sidebar destinations and conversations. Pointer selection in the agent dropdown leaves the closed control free of an outer outline and highlighted border.

Retain the `select` and its existing value binding. The opened menu keeps the renderer’s native behavior and platform styling.

## Risks / Trade-offs

The default height is 36 CSS pixels. Verify the largest supported UI text setting and allow the shared control height to grow if the text would otherwise clip.
