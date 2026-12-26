---
id: openspec.specs.generative-agent-surfaces.spec
title: generative-agent-surfaces Specification
type: spec
area: openspec
status: active
summary: Let agents present structured, inspectable results in chat while preserving the written answer and the provenance needed to understand what was reviewed.
tags: [openspec, wards, chat, desktop]
updated: 2026-12-19
---
# generative-agent-surfaces Specification

## Purpose

Let agents present structured, inspectable results in chat while preserving the written answer and the provenance needed to understand what was reviewed.

## Requirements

### Requirement: Ward agents explicitly opt in
Karta SHALL allow a ward agent to opt in to generated result cards in its settings. Existing definitions SHALL default to off. Karta SHALL offer publication only to an opted-in ward agent acting as the root of its own chat.

#### Scenario: Existing agent opens a chat
- **WHEN** an existing agent has no Generative UI setting
- **THEN** it uses its existing reply behavior

#### Scenario: Root delegates a research review
- **WHEN** an opted-in agent delegates work to a companion
- **THEN** the companion contributes its normal findings and the root can present them in its result

### Requirement: A supported result can include a read-only card
Karta SHALL render a valid card with its completed assistant reply using a built-in component catalog. The written answer SHALL remain readable and the card SHALL offer only host-controlled viewing interactions.

#### Scenario: A card stages successfully
- **WHEN** the runtime accepts the first card in a run
- **THEN** the next model call writes the final answer without tool access or an extra budget checkpoint
- **AND** a duplicate publish in the same model response preserves the first accepted card
- **AND** the runtime commits the card only with a nonempty final answer

#### Scenario: Deep Research presents evidence
- **WHEN** an opted-in research run returns a valid result card
- **THEN** the reader can scan the findings and comparison data and expand evidence details with keyboard or pointer
- **AND** the browser and desktop present the same content and controls

#### Scenario: Finance and sports agents present different layouts
- **WHEN** opted-in finance and sports agents compose cards from the shared catalog
- **THEN** a finance comparison preserves supplied currency, units and as-of time, and a sports recap preserves supplied event time and result status
- **AND** both render without an agent-specific frontend

#### Scenario: A WhatsApp workflow prepares a message
- **WHEN** an opted-in agent returns a WhatsApp conversation summary or message draft
- **THEN** Karta can show it as a local preview alongside the written reply
- **AND** generating, viewing, reopening, or copying the preview does not send a message

#### Scenario: A host has no card renderer
- **WHEN** a client displays a result without supporting its catalog
- **THEN** the written reply still carries the essential findings, caveats, and draft text relevant to that result

#### Scenario: Output is invalid or unsupported
- **WHEN** a payload is malformed, unsupported, oversized, or requests an operation outside the viewing catalog
- **THEN** the runtime refuses the payload and the conversation can still deliver its written answer
- **AND** the client does not interpret the refused content as UI

### Requirement: Review attribution comes from recorded work
Karta SHALL derive companion review attribution from the current run’s recorded delegation events. The card SHALL distinguish reviewer completion from findings and SHALL link to the corresponding recorded work only when that reference resolves in the same conversation.

#### Scenario: Reviewer completed with material findings
- **WHEN** a persisted reviewer completion records findings for the run
- **THEN** the card can show that the review completed and let the reader inspect it
- **AND** reviewer completion alone does not imply approval or factual verification

#### Scenario: A surface claims a missing or unrelated review
- **WHEN** the model attributes review to a missing, unfinished, or unrelated child
- **THEN** the surface gives no completed-review attribution for that child

### Requirement: Research scripts can publish a result card
Karta SHALL permit a root research shell step to use the same guarded publication operation when its outer command explicitly includes `karta ui publish --json`. The bridge SHALL accept the first approved candidate only and SHALL bind that authority to the active shell step. The model history and transcript SHALL retain a bounded command summary and publication receipt. The draft SHALL remain in the approved saved surface, and the final answer shall be written in a tool-free round. Quick Chat retains direct mediated publication.

#### Scenario: Desktop distribution runs a publication script
- **WHEN** the agent calls `cd . && karta ui publish --json …` with a valid image or chart draft
- **THEN** the run shim invokes the dedicated `karta-bridge` binary or the daemon's explicit bridge mode
- **AND** the desktop window executable is never invoked
- **AND** the published card and images replay on desktop and mobile.

#### Scenario: An indirect or expired script call tries to publish
- **WHEN** a shell step does not declare publication or its authority has ended
- **THEN** the bridge refuses publication and provides guidance for an explicit command.

### Requirement: Cards replay with their final answers
Karta SHALL associate the published card with the final answer that owns it. Reload, reconnect, and pagination SHALL recover the same card once. An interrupted, failed, or cancelled run SHALL leave no published card from that attempt.

#### Scenario: User reconnects at completion
- **WHEN** the user reconnects after a successful answer is committed
- **THEN** chat replay shows the answer and its card without duplication

#### Scenario: User stops a run after a candidate card is staged
- **WHEN** the run is interrupted, fails, or is cancelled before finalization
- **THEN** no candidate appears as an authoritative result on reconnect

#### Scenario: Product restarts at the publication boundary
- **WHEN** the product stops before the answer and its card commit or after commit before broadcasting
- **THEN** replay shows no card in the first case and recovers the final answer with its card in the second

#### Scenario: A later turn fails in the same conversation
- **WHEN** a later run fails after an earlier run published a card
- **THEN** the earlier card remains attached to its original answer and the later run publishes no card

#### Scenario: Agent is disabled after a card was published
- **WHEN** the user turns Generative UI off for that agent
- **THEN** future turns use written answers while historical cards remain readable

### Requirement: Cards can show charts, local images, and stickers
Karta SHALL render bounded bar and line charts with a readable values table. Opted-in ward agents SHALL be able to attach a PNG or JPEG from their own ward's `.attachments` folder, with alternative text, a caption, and optional numbered annotations. The card SHALL display the saved image and provide an unmarked full-size view. Images SHALL be stored locally with the owning reply and served by that reply's asset identifier. Stickers SHALL come from the built-in set and remain previews.

#### Scenario: A record includes a visual comparison
- **WHEN** an agent publishes a valid chart, optionally alongside a local image or sticker
- **THEN** the card shows the visual and its accessible text or data
- **AND** the written reply stands on its own

#### Scenario: An image cannot be read from the active ward
- **WHEN** a draft requests an external URL, an unsupported image, or a file outside the active ward attachment directory
- **THEN** Karta refuses that draft before publishing
- **AND** the client never fetches a model-supplied address

#### Scenario: A comparison calls for photos of several options
- **WHEN** the agent can verify photos for more than one requested option
- **THEN** its publication guidance shows how to stage the images together in one card
- **AND** any missing images remain identified in the written comparison

### Requirement: Root recall outcomes are observable
Karta SHALL record whether the root prompt received Alaya context, with counts when records are included. The event SHALL omit the query and recalled contents.

#### Scenario: Automatic recall has no matching records or fails
- **WHEN** enabled recall finds no results or is unavailable
- **THEN** the run continues and records that outcome on the timeline

### Requirement: Quick Chat can publish read-only result cards
Karta SHALL offer the existing card publication capability to regular Quick Chat through its single Bash definition. An exchange SHALL accept at most one card and persist it with a nonempty final answer, its image assets, and its publication event. The next request after staging SHALL be tool-free. Unhosted image reads SHALL stay inside Quick Chat's run directory attachments. Hosted reads SHALL stay inside the pinned active ward.

#### Scenario: Reopen a Quick Chat comparison
- **WHEN** Quick Chat publishes two or more images in consecutive blocks
- **THEN** the chat displays one manual carousel with thumbnails, captions, and full-size viewing
- **AND** replay restores the card and images using the saved reply
- **AND** the same carousel renders earlier saved cards in agent chats
