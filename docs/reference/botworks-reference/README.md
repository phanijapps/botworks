---
id: docs.reference.botworks-reference.README
title: Approved Botworks reference
type: reference
area: reference
status: active
summary: This directory freezes the interactive prototype approved by the operator on 2026-12-18.
tags: [reference, desktop, wails]
updated: 2026-12-19
---
# Approved Botworks reference

This directory freezes the interactive prototype approved by the operator on 2026-12-18. It is the visual reference for implementation in the browser and Wails desktop.

- Open [index.html](index.html) to explore all four modes and the simulated controls.
- [concept.css](concept.css) defines the target geometry, typography, colors, spacing and motion.
- [geometry.json](geometry.json) records computed element bounds and styles relative to each rendered window. The capture used Chromium at 1440 × 920, device scale factor 1, bundled Inter loaded, light appearance, and the exact sample conversation.
- [captures/workbench.png](captures/workbench.png), [Focus](captures/focus.png), [Pocket](captures/pocket.png), [Monitor](captures/monitor.png), [Context](captures/context-window.png), [Log](captures/log.png), [Floating result](captures/floating-result.png) and [Icon study](captures/icon-study.png) are frozen visual references. Window-only captures include one antialiased edge row because the prototype was centered on a fractional pixel. The logical bounds in geometry.json are authoritative.
- [icon.svg](icon.svg), [icon-192.png](icon-192.png), and [icon-512.png](icon-512.png) are the approved assets. The PNGs are 8-bit RGBA.
- `sha256sum -c SHA256SUMS` verifies the approved source, measurements and image captures. Keep these files fixed during implementation.

The outer preview controls, desktop backdrop and example data are presentation aids. The window's interior is the visual target. Production uses the actual conversation, results, model selection, live context and controls; the reference data is used only in deterministic visual fixtures. The native shell owns its actual sizing and operating-system controls. The web presentation uses the same inner layout and supported in-page actions.
