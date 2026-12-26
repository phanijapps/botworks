---
id: docs.architecture.design.botworks-desktop-concept
title: Botworks brand and adaptable desktop
type: design
area: architecture
status: active
summary: The visual concept for the Botworks desktop workspace, as approved by the operator.
tags: [reference, wards, prompts, chat, session, contract]
updated: 2026-12-19
---
# Botworks brand and adaptable desktop

Status — Visual direction approved by the operator. The [frozen interactive reference](../../reference/botworks-reference/README.md) contains exact assets, CSS, geometry and screenshots. The [OpenSpec proposal](../../../openspec/changes/rebrand-botworks-adaptive-workspace/proposal.md), [design](../../../openspec/changes/rebrand-botworks-adaptive-workspace/design.md) and [sequential tasks](../../../openspec/changes/rebrand-botworks-adaptive-workspace/tasks.md) establish implementation and acceptance criteria.

## Identity

**Botworks** is a personal agent workspace. The name and amber-on-deep-petrol monogram evoke creating and running work. The mark joins a squared loop and a zigzag in one stroke with a small dot. Its rounded-square silhouette remains legible at taskbar size. The wordmark is lowercase in presentation, with the display name Botworks in product copy. Warm paper and soft sage keep the work surface comfortable for long sessions. Amber identifies the primary action and app identity.

The concept includes an original SVG and 192- and 512-pixel PNGs. The current brand manifest supports this asset format. Trademark and icon similarity checks remain open before adopting the brand publicly.

## One conversation, four window modes

The desktop toolbar uses one reversible Contract / Expand control between Workbench and Focus. Pocket and Monitor remain explicit mode choices. Browser clients follow the viewport without a native window resize control.

| Mode | Example window size | Purpose |
| --- | --- | --- |
| Pocket | 450 × 104 | A quick prompt accessible while using another desktop application. |
| Focus | 560 × 680 | A conversation with its existing composer and inline context meter. |
| Workbench | 1280 × 740 | Full chat, navigation, Outputs and Log, and agent configuration. |
| Monitor | 390 × 210 | A live run's current activity, actual progress when available, Stop, and return to the same conversation. |

The native window has a restrained integrated title bar with the mark, a draggable area, expand/contract, optional pin, and normal minimize, maximize and close controls. Workbench can contract to Focus, then Pocket. Pocket expands on demand. An explicit choice can open Monitor while an agent is working. Preserve the selected conversation, draft, run, model, scroll position and inspector preference across mode changes.

Use size and position transitions in the visual prototype. Production native resizing may be immediate if the window manager cannot animate smoothly. Keep the window inside the display work area, honor reduced motion, and restore the saved Workbench bounds when expanding. Maintain visible resize handles, keyboard access and reliable drag regions. Full-screen/maximize retains normal OS behavior. Windows and macOS support require native verification; Linux KDE is the initial desktop target.

## Ideas for the desktop interaction

- **Pocket hotkey.** Bring an existing window forward in Pocket mode from another application, ready to type. The shortcut is configurable and does not steal focus on unsolicited events.
- **Run monitor.** Contract a working agent to a compact window and optionally pin it. Progress comes from actual run events. Completion presents a result action that expands the existing conversation.
- **Floating results.** Open a generated result in a separate, optional child window. A comparison table can remain beside a browser or editor, with an explicit link to its conversation. The primary window continues to own the daemon lifetime.
- **Context expansion.** The context meter opens above the composer in Focus and Workbench, preserving the approved behavior. In Monitor, the current agent's context can be displayed when measured.
- **Edge docking.** Explore positioning Pocket near a user-selected screen edge. Native compositor behavior, multi-monitor bounds and keyboard navigation need testing before adding automatic docking.

The current Wails v3 window already owns the product daemon lifecycle. Wails offers frameless windows, explicit window sizing, drag regions and native window operations. Keep those calls behind the existing desktop platform boundary. A browser client continues to use the responsive workspace without desktop-only system controls. Avoid simulating native transparency as a required feature because its platform behavior differs.

## Sequential slices

1. Brand package — approve icon and wordmark; prepare the manifest and generated assets, preserving compatibility identifiers and storage paths per the current rebrand workflow.
2. Native shell — implement frameless Wails chrome, window controls, drag regions, resizing and startup/recovery screens; verify Linux WebKit parity.
3. Window mode transitions — add Pocket and Focus, then Workbench restoration; preserve conversation state throughout.
4. Monitor — bind compact run status and Stop to existing execution lifecycle; provide a return action and explicit pinning.
5. Floating result preview — reuse the existing result renderer and persisted session references in a child window; verify lifetime and focus behavior.
6. Hotkey and edge positioning — investigate platform behavior and validate through actual desktop tests before broad rollout.

The interactive browser prototype demonstrates the modes, simulated run progress, inspector navigation, context window and floating result. The visual reference is approved; implementation awaits the apply request.
