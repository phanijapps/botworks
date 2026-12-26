---
id: docs.architecture.design.chat-media-rendering-proposal
title: Chat media rendering
type: design
area: architecture
status: active
summary: The proposal for rendering media attachments in chat: what renders inline, in which process, and within what limits.
tags: [reference, wards, chat, session, contract, desktop]
updated: 2026-12-19
---
# Chat media rendering

**Status:** Draft for review, 18 December 2026.

## Problem and goal

A Karta agent can create a chart, photograph, poster or other image in its ward, then reference it naturally in a written answer:

```markdown
![Monthly performance (`reports/chart.png`)
```

Today the Markdown renderer removes every `img` element. The browser also has no contract for retrieving a ward-relative file. An image appears only when the agent separately publishes a valid Generative UI card. In a recent session, the agent successfully generated image files and referenced them in Markdown, but the saved replies contained no published surface. A desktop or mobile browser therefore had no image to render.

Karta should render ordinary Markdown images naturally, support safe inline HTML, and let the existing Generative UI catalog reuse the same image delivery mechanism. A mobile browser should see the same saved result as the desktop, including after reconnect or restart.

## Proven regression in native publication

The shell logs and process environment showed `KARTA_BIN` resolving to `desktop/bin/karta` with arguments `ui publish`. That executable opens the desktop window. The product selected its sibling by the ambiguous name `karta`, which is also the window's name. Earlier native cards still replay correctly; ordinary Markdown images were already excluded by the renderer.

The regression repair gives the internal client a distinct `karta-bridge` filename and ships it next to the desktop product. A product without that client uses its own `__karta` mode. Explicit research script publication is admitted through the guarded bridge for the active shell step. The outer command and output are summarized before entering model history; the bridge records the inner publication receipt. The scanner deliberately treats an unquoted literal publication marker conservatively, so an unquoted diagnostic echo of that marker may also have its output summarized. Quoted examples remain ordinary shell output. The existing card finalization and image API remain intact. This repair is independent of the proposed inline media contract below.

## Proposed product contract

| Presentation | Example | Behavior |
|---|---|---|
| Markdown | `![Chart (`reports/chart.png`)` | Display a responsive inline image at the reference position. |
| Inline HTML | `<figure><img src="reports/chart.png" alt="Chart"><figcaption>Monthly result</figcaption></figure>` | Render the image and caption using the same asset reference. |
| Generative UI | `Chart`, `Image`, consecutive `Image` blocks | Retain native interactive chart, gallery, annotation and data-table controls. |
| HTML artifact | An agent-created dashboard file | Open in a dedicated artifact viewer. Interactive artifacts are a later slice with their own isolation contract. |

The agent can use ordinary Markdown or allowed HTML without making a separate publication call. A carousel or interactive chart still uses the native surface contract when that presentation is requested. The written reply accompanies all three presentations.

## Architecture

```mermaid
flowchart LR
    A[Agent final reply] --> P[Extract image references]
    G[Generative UI draft] --> R[Reply asset resolver]
    P --> R
    W[Pinned ward or run directory] --> R
    U[Committed chat attachment] --> R
    R --> V[Validate and normalize raster]
    V --> S[Reply-owned asset store]
    S --> D[Daemon asset API]
    A --> M[Saved message and media manifest]
    M --> C[Markdown and safe HTML renderer]
    M --> N[Native result card renderer]
    D --> C
    D --> N
    C --> B[Desktop and mobile]
    N --> B
```

### Reply preparation

1. Recognize actual Markdown image nodes and allowed inline HTML image elements using the renderer's supported syntax. Ignore fenced code, escaped examples and ordinary text. Read each declared reference once; do not search unrelated ward folders or infer an image from a filename mentioned in prose.
2. Resolve relative paths against the execution's captured ward or unhosted run directory. A reference to an uploaded attachment must resolve through its committed conversation ownership record. The backend uses a pinned source and the existing ward boundary. No arbitrary filesystem read is exposed through HTTP.
3. Validate bytes and dimensions and normalize supported raster formats with the existing surface image processing policy. Begin with PNG and JPEG, eight unique images per reply and a 16 MiB total normalized size ceiling. Retain the existing four-image limit for a native carousel. Enforce limits before and during reads and encoding.
4. Save the written answer, resolved media manifest and immutable image bytes together in one transaction. Deduplicate repeated references within the reply. Record actionable per-reference failures and continue with the written answer when a file cannot be imported.
5. Return the media manifest with the normal message API. Commit before emitting the completion/publication event so all clients can fetch the same asset. The client displays a pending placeholder during streaming and resolves images after the saved reply arrives.

### Asset delivery

The proposed wire shape is illustrative until the OpenAPI change is reviewed. Use opaque asset IDs assigned by the daemon and a reply ownership check:

```http
GET /api/chat/messages/{message_id}/assets/{asset_id}
```

```json
{
  "id": "asset-id",
  "reference": "reports/chart.png",
  "media_type": "image/png",
  "width": 1200,
  "height": 800,
  "status": "ready"
}
```

`reference` is the authored, safe relative spelling used for matching the message image node; the response never exposes an absolute path. Failed references carry a typed reason and display the image's alternative text plus a short explanation. The asset endpoint serves confirmed bytes only and verifies both the owning message and asset ID. It follows the existing daemon client access policy. The API must not accept paths or external URLs as fetch targets.

Reuse the existing reply-owned `surface_assets` storage and image normalizer where practical. Introduce a small common reply asset interface so the physical implementation can change without altering the API. Existing surface image URLs stay compatible, backed by the same reader when migrated. Committed user uploads retain their existing attachment ownership and download contract. Conversation deletion removes owned result assets; interrupted runs cannot leave published media. Reopening a reply remains independent of source-file edits or deletion.

### Inline HTML policy

Allow the conversational HTML subset already used for prose and extend it with `img`, `figure`, `figcaption`, `details` and `summary` after testing the sanitization behavior. Resolve Markdown and HTML images through the same saved manifest. Preserve alternative text, captions, layout within the conversation column, keyboard access and full-size viewing. Use the existing frontend sanitization layer with a controlled rewrite to a same-origin, daemon-issued asset URL. Reject arbitrary image URLs and remove active content, event attributes, styles and unapproved URL-bearing attributes. A failed or missing manifest entry produces a visible fallback and no browser fetch.

For this initial release, raw SVG, iframes, scripts, video/audio, CSS-defined image resources, `srcset`, data URLs and external network image loads remain outside the inline HTML allowlist. Additional media types can be introduced through explicit decoder and renderer contracts.

### External images and HTML artifacts

An external image is a separate acquisition step. An agent may download an image through its existing authorized execution tools, verify its source and save it into an approved workspace. The reply asset resolver then treats it as a local file. Reading or reopening a conversation must never trigger a network request to the original image host. A dedicated URL importer, including redirect and network address policy, can be proposed later if required.

An HTML artifact is an authored document, with a separate manifest for its resources. A future viewer must use an isolated execution context with a restricted resource policy, no access to daemon credentials or APIs, and explicit handling for a user's outbound navigation. JavaScript-enabled documents require a reviewed isolation design and should be delivered in a later change. The current proposal covers passive inline HTML and local raster images first.

## Delivery slices

| Slice | Scope | Acceptance |
|---|---|---|
| 0 | Ratify media contract and trust boundary | Decide ownership, manifest shape, limits, source authority, replay and compatibility. |
| 1 | Reply asset resolution and delivery | A mocked agent writes a PNG at a ward-relative path and references it in its answer. The daemon saves bytes atomically and the generated API retrieves exactly that image. Existing native image cards still replay. |
| 2 | Markdown and safe HTML rendering | The same saved response renders both Markdown images and HTML figures in Chromium and the Wails WebKit engine at desktop and mobile widths. Rejected paths never cause a browser request. |
| 3 | Agent presentation reliability | Provide concrete native chart and carousel examples, align the 4 KiB command and 12 KiB draft limits, distinguish explicit visual requests from optional summaries, and allow bounded correction of invalid publication attempts. |
| 4 | Legacy conversation recovery | Provide a preview of existing broken relative image references. A user-confirmed repair can snapshot still-available files from the correct ward and associate them with the historical reply. Report missing files and never guess a path or silently bind changed source files. |
| 5 | HTML artifact viewer | Follow-up design for saved HTML documents and isolated interactive rendering. Evaluate resource manifests, offline operation, navigation and capabilities separately. |

Slices 0–2 resolve the immediate mobile problem. Slice 3 improves native interactive presentation reliability across agents. Slice 4 recovers existing conversations when the referenced files can still be located. Slice 5 introduces a separate presentation capability.

## Verification and edge cases

- Markdown and inline HTML referencing the same image, multiple inline images, repeated references, quoted filenames, spaces, percent encoding, query strings, fragments and escaped markup.
- Valid nested ward paths, missing files, renamed or replaced wards, unhosted sessions, traversal, absolute paths, symlinks, hardlinks, oversized files, malformed bytes and MIME mismatch. The resolver must fail closed when source authority changes.
- Mixed valid and invalid images, partial import failure, cancellation, concurrent source changes, restart before or after commit, reconnect, compaction, conversation deletion and existing cards.
- Browser attempts to fetch another message's asset or a model-supplied external URL; no unintended network requests. Check sanitized HTML specifically for event handlers, scripts and dangerous URL forms.
- Responsive image dimensions, loading and error states, alt text, captions, keyboard interaction, full-size viewing, mobile portrait and landscape, and native chart and carousel parity.
- Contract fixtures with a scripted loopback provider through real Quick Chat and named-agent runs, plus a consented configured-model evaluation against explicit chart, image and carousel requests. The latter measures generation reliability separately from deterministic rendering.

Implementation follows the contract-first workflow: update `contracts/openapi.yaml`, regenerate clients, implement the backend and frontend, then run relevant engine, daemon, product, Chromium and WebKit checks. This proposal requires ratification before implementation.
