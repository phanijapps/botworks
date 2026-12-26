---
id: docs.architecture.design.artifact-publishing-implementation-plan
title: Botworks artifact publishing — implementation slices
type: design
area: architecture
status: active
summary: The implementation slices for artifact publishing, each with its scope and its acceptance.
tags: [reference, memory, wards, hooks, chat, timeline]
updated: 2026-12-19
---
# Botworks artifact publishing — implementation slices

Status: first agent-driven vertical release implemented and locally deployed. Static HTML/SVG and basic revision management are included; interactive HTML, Office converters, multi-file packages and external guest sharing remain follow-up slices. The initial release is agent-driven. Users request publication in chat; the artifact library has no manual upload or publish button.

See [reviewed product and architecture brief](artifact-publishing-proposal.md) for the behavior and the Botworks Artifacts visual prototype for the layout.

## Small code surface

The existing application shell is substantial: App.svelte is 734 lines, Sidebar.svelte is 582, ContextPanel.svelte is 544, and shared/api/client.ts is 2,068. Keep feature state, queries, renderers, and lifecycle rules inside the artifact feature and its daemon service. The existing shell receives a destination, route and viewer callback only. Preserve the 500-line hand-written Go file budget and natural package boundaries in ENGINEERING_RULES.md.

### Backend ownership

| Location | Responsibility |
| --- | --- |
| zh/domain/artifact.go | Small stdlib-only seam for preparing a bounded file snapshot, approving its commit, cancellation and publication receipt. Includes opaque artifact/revision IDs and trusted run provenance. |
| daemon/artifacts/ | Sole durable authority for published artifacts. Start with catalog.go (metadata/index/read queries), publication.go (staging, commit, version pointer, abort/recovery) content.go (open committed content, hashes and cleanup), and settings.go (small persisted artifact feature policy). Split lifecycle code when it becomes a distinct responsibility. Add a short AGENTS.md. |
| engines/einohand/artifact.go | Agent command, input validation, approved run/ward source read and engine hook integration. Same command on the existing model-facing Bash facade. Named-agent bridge and Quick Chat reuse the capability and its receipt. Add a mapping to existing command dispatch and inventory. |
| agent-jk/wards/ | Extend the product's pinned ward source reader with a narrow streaming generated-file read. Reuse identity, same-epoch and source-commit guards. The engine does not construct ward paths or import the product. Unhosted files use the captured run root. |
| daemon/boot/ | Instantiate one artifact service, bind the domain seam to both engine and Quick Chat, expose the read/lifecycle service to server. Keep wiring in its own small function. |
| daemon/server/artifacts.go | Thin generated-contract handlers for catalog, metadata, content and existing-publication management. Reuse daemon request guards and error conventions. Split content handlers only if warranted. |
| contracts/openapi.yaml | Typed read/lifecycle routes, artifact event fields and safe response types. Regenerate before implementation. Viewer navigation belongs to the product SPA and direct content belongs to the API, including the headless daemon. |

The service stores immutable bytes under one artifact store in the daemon home. A versioned artifact manifest contains stable identity, revisions, current pointer and publication state. Atomic manifest replacement makes the current pointer and status consistent. A rebuildable in-memory index supports bounded listing and filters. Every committed revision records byte digest, media type, original name and provenance. Staging capacity is reserved and bounded; abandoned staging is removed during recovery. A referenced blob remains available until all revisions and admitted reads release it.

The engine authorizes the source and prepares a bounded snapshot before the outer shell hook completes. Once the step approves, commit under the same source epoch. A cancelled or blocked step aborts staging. A completed publication stays available when later work fails. A durable event ID in the manifest supports idempotent timeline delivery and recovery using existing event persistence. The catalog remains available while an assistant final response is pending.

First release command is:

    karta artifact publish --file outputs/report.pdf --title "Research report"

Add an artifact ID and expected revision argument when the revision slice lands. Keep help, validation and authorization in the capability implementation. The command returns stable viewer/direct-file URLs and immutable revision URLs after commit. Quick Chat uses its direct command dispatcher; nested shell support in Quick Chat is an independent capability.

### Frontend ownership

| Location | Responsibility |
| --- | --- |
| shared/api/artifacts.ts | Artifact-specific contract-derived API bindings. Extract the existing general GET/error transport from client.ts into a shared transport module and keep compatibility exports; existing callers retain their behavior. Extend only the request behavior the new contract needs. |
| entities/artifact/ | Common contract-derived artifact types, display state and a compact ArtifactCard with action callbacks. One catalog query/cache for the active scope, invalidated on publication events. |
| features/artifacts/Artifacts.svelte | Global library, search/filter, gallery/list layout and empty/loading/error states. Own view-local state. |
| features/artifacts/ArtifactViewer.svelte | Viewer toolbar, version selection, full-screen/expand callback, selected immutable revision and format preview selection. |
| features/artifacts/ArtifactLinks.svelte | Existing-publication link dialog. Copy viewer or direct file address, show current access scope. External sharing controls arrive with the sharing slice. |
| features/settings/Artifacts.svelte | Daemon-backed master switch and optional preview/interactive/share settings using existing Settings section patterns. |
| features/artifacts/ArtifactVersions.svelte | Revision history and lifecycle dialog when version management is delivered. |
| features/artifacts/previews/ | Add concrete preview components as each format requires them. Begin with safe image/PDF or generic download. Use existing AttachmentPreview and browser capabilities where practical; extract common pieces only when callers actually share them. |
| app/App.svelte, app/Sidebar.svelte | One Artifacts destination, lazy feature route and selection/open callback. Use app layout rules for desktop expand and narrow full-screen viewer. |
| app/OutputsPanel.svelte, features/chat-stream/Chat.svelte | Render compact shared artifact cards using session-scoped catalog and committed receipt/event IDs. Open the stable viewer address in a new browser tab or the native artifact webview. Existing result cards, source links and uploads retain their current purpose. |

A shared artifact entity is used by chat, Outputs and the library so that a successful publication or revision is visible consistently. Stable IDs are the source of identity. The workspace retains only library navigation and transient panel state. Stable artifact viewer URLs mount a dedicated content window with a compact Botworks overlay, no workspace sidebars, and version and sharing actions in its options menu. Artifact rendering stays out of the server and app shell. Use the existing Signature theme tokens and one surface on narrow screens.

## Feature settings and enforcement

Use a small artifact-specific settings record under the daemon-owned local configuration tree, with generated GET/PUT /api/artifacts/settings bindings and atomic writes. Do not introduce a general feature flag service or a second copy in browser local storage. Default Artifacts and rich previews to enabled, with interactive HTML and external sharing off. Settings remain available when the master switch is off.

The publication service consults this policy at admission and commit. The engine uses the same live policy to offer its command and help text; a stale command is rejected rather than committing after disable. The server checks it on catalog/viewer/content routes; the UI uses the daemon value to hide artifact navigation and actions. Disable preserves manifests, bytes and revision history, cancels uncommitted staging/preview work, and prevents new reads or publication. Re-enable restores the local library and published addresses. Settings are synchronized across clients through the existing daemon transport.

Add optional subordinate controls when their implementations land. Rich previews gate converters; static/basic preview and downloads remain available. Interactive HTML gates the isolated active renderer. External sharing gates guest-link creation and access, and turning it off revokes existing shares. A capability missing from the running build is shown as unavailable. No per-format flags, restart prerequisite, or new feature configuration subsystem.

## Sequential delivery and stopping points

Each slice is independently verifiable and carries its own package and UI changes. Build a complete vertical path before broad format support.

| Slice | Minimal deliverable | Verification / stop condition |
| --- | --- | --- |
| 1. Store, content and settings | Domain seam, atomic local publication service, manifest, master settings policy and streamed content reader; contract-backed list/detail/immutable/latest content endpoints. Service-level fixture publishes a PDF. | Exact bytes/hash after restart, abort, duplicate request, stale expected revision, corrupt manifest, quota failure, concurrent read/delete and correct HEAD/range responses. Toggle during staging prevents late commit; re-enable restores saved artifacts. |
| 2. Agent publication | Single publication command for named-agent and Quick Chat paths; hook/epoch admission, committed receipt, durable event. Read-only catalog card appears in Outputs. | Scripted agent publishes a real PDF; direct URL returns exact bytes. Cancelled/failed/blocked steps leave no committed artifact. Successful publication survives final reply failure. |
| 3. Library and viewer | Lazy Artifacts route, existing sidebar destination, search/type/workspace filters, compact chat/Outputs cards, Settings → Artifacts, viewer with open/download/copy links and responsive single-surface behavior. | Artifact appears globally and in its conversation. Reopening a copied viewer URL on a phone succeeds; unsupported format has a working download. Verify desktop, 320–800px, and Wails WebKit. |
| 4. Essential previews | Raster image/GIF, PDF, text/Markdown/CSV and native supported audio/video; generic fallback. | Real files render with correct preview/download disposition, bounded preview errors. |
| 5. HTML/SVG and Office | Safe static standalone HTML with isolated resource policy; SVG safe preview. Add optional local Office conversion for PPTX/DOCX/XLSX once a converter is proven. Review interactive HTML and multi-file manifests independently. | Artifact isolation tests pass. Converter unavailable/failed still permits publishing and downloading. |
| 6. Revisions and lifecycle | Agent revision command, history, promotion, unpublish/delete and source detachment in existing confirmation flows. | Stable viewer/content URLs track current revision, old URLs remain reproducible while published, unpublish fences address access, conversation/ward deletion behavior matches the reviewed brief. |
| 7. Optional sharing | Separate dedicated guest ingress, scoped revocable links, canonical origin setting. | Explicit operator configuration and authorization, exact revision scope, expiry, revocation and no management/API or transcript exposure. |

**First useful release is slices 1–3**: an agent publishes any bounded eligible file, the user sees it in chat and the library, opens a stable endpoint and downloads the original. Slices 4–6 improve the viewer and lifecycle. Slice 7 is a distinct externally reachable capability. The manifest accounts for version identity from the start; revision UI and more elaborate preview types arrive only when their slices are implemented.

## Guardrails for keeping the code small

- Publication through the agent capability only. The initial release has no manual file picker, browser upload handler, general directory browser, automatic publishing of discovered paths, or user-supplied filesystem path API.
- One authoritative content store, one engine seam, one shared client query layer and one app viewer callback. Conversation storage keeps event/provenance references.
- Start with a single-file publication. Add package manifests, conversion workers, interactive rendering and external share management in their dedicated slices. Introduce preview selection when the second renderer needs it; a registry or plugin API can wait for a real extensibility requirement.
- Reuse generated Go and TypeScript contracts, existing ward identity checks, run bridge hooks, eventbus, attachment preview components, shell routing and layout primitives. Keep changes to existing API client transport narrowly scoped.
- Keep new package files cohesive and below the repository's 500-line Go limit. Existing large Svelte components receive small integrations; new feature files own one view or state concern.
- Test each runnable slice against its stated acceptance. Run relevant contract generation, unit/race tests, frontend type checks, browser/mobile/Wails checks, then repository verification and the read-only reviewer before calling implementation complete.

## Available optional capabilities

Office conversion uses the explicitly installed local LibreOffice runtime. Interactive HTML renders through a dedicated Chrome worker with isolated storage and network, forwarding input and rendered frames. Both workers run under bounded systemd user scopes. Guest links pin an immutable revision and expire or can be revoked; the dedicated loopback listener serves images and PDFs inline and other originals as downloads. External HTTPS routing requires operator configuration. Multi-file packages remain a separate slice.


## Markdown and visual card previews

- A Markdown revision is recognized using its MIME type and a textual legacy filename fallback. The dedicated viewer uses the existing sanitized Markdown parser, document typography, responsive tables and code-copy controls. The source toggle uses the exact original bytes decoded as text. Existing artifacts require no publication change.
- Library and compact conversation cards use a shared, lazy preview component. It renders safe Markdown and CSV excerpts, the existing static HTML/SVG sandbox and direct raster images. PDF and Office cards request a first-page PNG from the local daemon. Office spreadsheets use the first rendered sheet page. The thumbnail worker uses the existing isolated converter process model, a bounded request queue, timeout, size-limited output and a small in-memory revision cache. Unsupported formats or unavailable converters keep the file-type fallback.
- Rich previews controls card previews and optional converters. The full Markdown viewer is a basic capability. The original, stable URLs, revision policies and user-controlled guest sharing remain in place.
- The separate guest listener renders Markdown using a safe server-side parser with a resource-blocking content security policy, bounded render admission and output. Guest download links remain scoped to the published immutable revision.
