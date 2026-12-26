---
id: openspec.changes.archive.2026-12-13-desktop-shell-polish.verification
title: Desktop shell polish — verification
type: change
area: openspec
status: archived
summary: The Linux Wails binary opened centered in a decorated Openbox window at 1280 × 800 logical pixels.
tags: [openspec, desktop, wails, frontend]
updated: 2026-12-14
---
# Verification

## Desktop window

The Linux Wails binary opened centered in a decorated Openbox window at 1280 × 800 logical pixels. The window manager enforced the 960 × 640 minimum, accepted a move, and restored the original size after maximize and restore. Closing the window shut down its product process. At 2× scaling it opened at 2560 × 1600 physical pixels and advertised a 1920 × 1280 physical minimum.

The WebKitGTK test exercised the 960 × 640 viewport. It checked the focused Name field and submit button by hit-testing both. It also checked that the footer remained reachable when the extra-large font size and expanded Advanced settings made the body scroll.

macOS and Windows native window checks were unavailable in this Linux workspace.

## Preferences and fonts

The real product smoke test saved Geist and Large through the Appearance section, read the matching YAML, restarted the daemon, and confirmed that the browser restored both settings. The browser suite also checks preferences writes, rollback ordering, independent section updates, and reset behavior. The four bundled font subsets total 150,828 bytes. The production JavaScript and CSS builds stayed below the reported size references.
