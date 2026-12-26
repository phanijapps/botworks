---
id: openspec.changes.rebrand-botworks-adaptive-workspace.tasks
title: Rebrand botworks adaptive workspace — tasks
type: change
area: openspec
status: active
summary: - [x] 1.1 Verify the approved reference hashes with sha256sum -c SHA256SUMS in docs/design-docs/botworks-reference; build the deterministic reference-vs-product capture harness with the exact fixtu…
tags: [openspec, memory, connector, chat]
updated: 2026-12-19
---
# Tasks

## 1. Brand assets and frozen visual baseline

- [x] 1.1 Verify the approved reference hashes with `sha256sum -c SHA256SUMS` in `docs/design-docs/botworks-reference`; build the deterministic reference-vs-product capture harness with the exact fixture, matching viewport/font/DPR and documented masking rules. Capture the existing implementation and confirm the harness detects genuine geometry and color mismatches.
- [ ] 1.2 Apply the Botworks manifest with the exact approved SVG-derived PNG assets and wordmark through `task brand:apply`; update the generated presentation, brand constitution and product docs in the same slice. Verify `task brand:check`, existing brand tests, PNG asset hashes, native loading/failed pages, browser favicon, and an existing installation retaining its identity and data.
- [ ] 1.3 Bundle the exact reference Inter font and approved default typography. Verify the measured font family, weights, tracking, line heights, font loading and accessibility labels in browser and Wails. Attach brand and type specimens and compare to the icon-study reference.

## 2. Shared design system and workspace geometry

- [ ] 2.1 Implement the exact approved default Signature light palette using the theme registry and semantic roles. Verify exact solid sRGB values, contrast, focus and alternate palette invariants with unit tests and rendered swatches. Preserve existing theme IDs, choices and saved preferences.
- [x] 2.2 Implement the shared 45 px chrome, 67 px rail, 205 px conversation index, 743 px center and 265 px inspector at 1280 × 740. Retain resizable panels and user preference semantics. Verify computed geometry within 1 CSS px of the frozen reference and compare matched Chromium images.
- [ ] 2.3 Implement the approved responsive layout at 1000/800/460 px, preserve access to destinations and inspector through existing drawer controls, and supply approved-default restoration. Verify panel arithmetic, keyboard navigation, 320 px and 200% text/zoom reflow, alternate theme geometry, and persistence.
- [ ] 2.4 Deliver the exact shared navigation and text/icon/button states, including spacing, avatar size, selection and hover. Compare default and interactive screenshots against the reference and verify agents, chats, schedules, memory, connectors and settings destinations still work.

## 3. Conversation, result, composer and inspector fidelity

- [ ] 3.1 Match the reference conversation heading, transcript, user bubble, agent identity, completed status and result/card typography, geometry, table spacing and controls. Use real saved messages and result surfaces. Verify matched fixture screenshot and saved-result, Markdown and long-content tests.
- [ ] 3.2 Match the exact bottom-composer dimensions, model selector, attachment/agent tools, context meter, Send button, field states and context detail window. Retain live token estimate and compaction behavior, draft persistence, model overrides, attach/drop, keyboard input and exact-run Stop. Verify browser interaction, reduced-motion and reference/context-window captures.
- [ ] 3.3 Match the reference inspector tab bar, Outputs cards, files, sources and Log. Retain outputs, native result actions, log turn links and replay behavior. Verify both tab screenshots and existing keyboard/preference tests.
- [ ] 3.4 Capture the complete 1280 × 740 workbench from the actual browser and the actual Wails rendering with the same fixed fixture. Check measured geometry, palette and screenshot difference, then review every residual deviation with the operator before proceeding. Apply the approved preset to the operator's existing installation through the existing preference controls (theme, light scheme, default type and panel sizes only), leaving all unrelated user content and preferences available.

## 4. Frameless native window and responsive browser chrome

- [ ] 4.1 Build the actual frameless Wails shell with the reference title bar, native drag regions, resize edges, maximize/restore, minimize and close controls using the supported desktop adapter. Verify window actions, focus, startup/recovery, placement, native browser isolation and real-product lifecycle tests on Linux KDE/WebKit.
- [ ] 4.2 Connect shared mode controls to browser in-page layout or native window actions as appropriate. Keep visual geometry and shared controls identical while platform-specific controls use genuine OS capabilities. Verify keyboard paths, browser navigation and both client screenshots; document native-only behavior.

## 5. Pocket, Focus and reversible Workbench

- [ ] 5.1 Implement Focus (560 × 680) with the 45 px chrome, single conversation, exact reference padding and composer. Preserve current draft, cursor, active model, transcript and run state. Compare with the frozen Focus capture and verify long conversations scroll without shrinking result cards.
- [ ] 5.2 Implement Pocket (450 × 104) with the 30 px chrome and 74 px prompt region, exact mark, input, send and expansion. Verify a pocket prompt goes through the actual current conversation submission path, shows errors and preserves drafts. Compare with the frozen Pocket capture.
- [ ] 5.3 Implement reversible size restoration, native desktop bounds clamped to the active monitor, user resizing, explicit mode choice, and reduction of transition under reduced-motion. Verify repeated transitions, changing display size, active streaming, keyboard, hidden drawers, one session stream, and native geometry for each supported mode.

## 6. Monitor and deliberate pinning

- [ ] 6.1 Implement Monitor (390 × 210) with the exact approved layout and real execution status, measured progress where available, unknown-progress state, exact run Stop, and return to the same conversation. Verify queued, running, terminal, stale/reconnecting, failed, cancelled and completed runs with matched fixture and real event-driven tests.
- [ ] 6.2 Integrate explicit native pin/unpin, preserve working window state through mode switches and keep the monitor from stealing focus or changing size on unsolicited events. Verify native behavior and accessible pin state. Preview the same monitor content inside a browser layout.
- [ ] 6.3 Investigate configurable summon hotkey and user-selected edge positioning on the pinned Wails version and Linux compositor. Deliver supported behavior only with actual multi-display and shortcut collision evidence; record platform-specific limitations. These are desktop extensions beyond the frozen appearance.

## 7. Floating result surfaces

- [ ] 7.1 Implement the floating result visual using the existing result renderer and the approved floating-result reference. Open and dismiss in-browser panels, preserve result data/actions, and verify focus, large and complex results, and screenshot parity.
- [ ] 7.2 Implement the native optional result child window through the existing desktop adapter. Use the same locally authorized product data, with a return-to-conversation action and independent child closure. Verify process lifetime, closing main/child windows, reload, accessibility and native screenshots.

## 8. Integrated acceptance and release

- [ ] 8.1 Compare the frozen reference with final matched Workbench, Focus, Pocket, Monitor, Context, Log and floating-result screenshots. Publish side-by-side and diff evidence, list each permitted platform/dynamic-content difference, and obtain operator acceptance of remaining visual deltas. Keep the reference hashes unchanged.
- [ ] 8.2 Run `task check:frontend`, `task test:frontend`, branding checks, `task build:desktop`, `task test:desktop`, relevant contract generation/tests if changed, and `task verify` after final edits; record real native visual evidence and address required reviewer findings. Report any genuine host or platform blocker without claiming the affected check passed.
- [ ] 8.3 Package and launch the final Botworks desktop and web build using the approved preset. Confirm health, displayed identity, the four modes, Outputs/Log, model/context and saved conversations in the running app. Update the product spec and delivery record and retain the prior build for rollback.

## Implementation evidence

The Botworks build is packaged and launched on the local desktop and web endpoint with the approved preset. The matched Chromium fixture captures Workbench, Focus, Pocket, Monitor, Context, Log and the floating result panel. It verifies that a draft survives mode transitions. Workbench geometry matches the approved 1280 × 740 grid and its latest raw pixel difference is 8.92%; visual acceptance remains open. Reference hashes pass. Frontend unit checks (132) and the focused agent-chat integration suite (13) pass. The broad browser run passed 211 cases before stopping at ten failures. All ten failed cases and the interrupted steering case passed on focused reruns after corrections. A run of the remaining 87 browser cases passed 17 before stopping at eight preference tests written for the former panel widths and docking defaults. Those assertions still need reconciliation and the remaining cases need execution. The last complete desktop retry encountered the host inotify limit during sidecar boot. The backend verification gate rejects the existing dirty contract without the contract-change flag. Native sidecar lifecycle checks and the WebKit layout/agent-creation, connector sources, model metadata, result-card and attachment checks pass in their separate invocations. The native result test exposed an unsupported-card title appearing in Outputs; result validation is now shared with the card renderer and the separate regression test passes. Native mode/shortcut/child-window acceptance and the complete regression suite require completion.
