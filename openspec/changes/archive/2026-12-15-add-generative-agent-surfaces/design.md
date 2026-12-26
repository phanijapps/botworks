---
id: openspec.changes.archive.2026-12-15-add-generative-agent-surfaces.design
title: Add generative agent surfaces — design
type: change
area: openspec
status: archived
summary: Karta’s browser and Wails window render the same Svelte application.
tags: [openspec, wards, providers, chat]
updated: 2026-12-19
---
# Design

## Context

Karta’s browser and Wails window render the same Svelte application. Final assistant rows arrive through the typed chat exchange or transcript sync. The Timeline Tree already tracks delegation and supplies the Work panel. The engine offers one model-facing Bash schema with mediated Karta capabilities. Ward agents handle different domains, so a useful result should draw on a shared catalog with layout choices appropriate to the task.

## Goals / Non-Goals

Deliver a read-only result card on eligible root turns with predictable persistence, keyboard access, and review attribution. Keep rendering and provider traffic inside the current Karta application boundaries. Live surface patching, arbitrary component functions, forms, external navigation from generated properties, and remote component catalogs are outside the pilot.

## Decisions

### Use a bounded A2UI v1.0 profile

| Factor | OpenUI Lang | A2UI v1.0 |
| --- | --- | --- |
| Model output | Compact text with positional component calls and a streaming parser. Useful when UI should appear progressively. | Named JSON properties, catalog identifiers, and separate view structure and data. Verbose for a model to author, convenient to validate and inspect in Go. |
| Svelte integration | Official Svelte 5 renderer. Its documented peer range covers Karta’s pinned Svelte version. A pinned package and Karta-owned component library could get a prototype running quickly. | The official web SDK list includes Lit, React, and Angular. The pilot needs a small Svelte adapter for its own catalog. It can use a local component map and does not require another UI framework. |
| Runtime integration | Use an existing provider and local parser. The optional Gateway supplies correction and failover, which would add an external dependency to this path. Validating and replaying a Lang program consistently across Go and web would need a deliberate design. | A finite JSON profile fits contract-first validation and durable replay. The fuller data model, actions, and function protocol require more policy before exposing them. |
| Channel delivery | OpenUI also documents a WhatsApp projection for its channel catalog. That is worth evaluating when an outbound messaging integration is in scope. | Keep the same saved result across Karta clients. A separate channel adapter can render a subset to a messaging platform and preserve the written fallback. |
| When to reconsider | Prefer a trial of the Svelte renderer if progressive rendering or measured generation overhead becomes the dominant problem. | Prefer the native JSON profile for saved results that share the same validation and replay path across agents. |

The OpenUI token claims come from its own benchmarks. Compare both encodings on equivalent Karta fixtures before drawing a token or latency conclusion. The OpenUI A2UI adapter uses OpenUI Lang statements in component slots, so an upstream A2UI JSON renderer cannot consume it as standard JSON components. Keep one protocol in production for the pilot. [OpenUI Lang overview](https://www.openui.com/docs/openui-lang/overview) · [OpenUI Svelte reference](https://www.openui.com/docs/api-reference/svelte-lang) · [OpenUI channels](https://www.openui.com/docs/surfaces) · [OpenUI A2UI compatibility notes](https://www.openui.com/docs/api-reference/a2ui) · [A2UI versions](https://a2ui.org/roadmap/) · [A2UI SDKs](https://a2ui.org/concepts/sdks/)

Pin the current v1.0 protocol schema revision and a bundled Karta catalog. Compile the model’s bounded JSON draft into valid v1.0 surface creation, component and data messages as needed. Karta assigns IDs and catalog version. Persist and replay one complete, validated snapshot in that profile. Treat the Karta catalog as an explicit requirement for an external renderer. Implement only the message forms the pilot emits. [A2UI v1.0 protocol](https://github.com/a2ui-project/a2ui/blob/main/specification/v1_0/docs/a2ui_protocol.md) · [A2UI catalogs](https://a2ui.org/concepts/components/)

### Publish through the existing agent runtime

Add an off-by-default `generative_ui` setting to existing ward agent settings and the generated API clients. The root prompt advertises the compact catalog only when the capability is offered. Add a mediated `karta ui publish --json …` verb through the existing inventory and hooks. Accept the verb only as a direct mediated call. Refuse it from inside shell scripts so a stored outer Bash command cannot reintroduce the draft on replay. The engine validates and stages one candidate for the current run attempt. The first approved candidate is retained, and subsequent publish calls are refused. The reply to the model is a short receipt. Fit the candidate below the mediated command size bound, including quoting overhead.

On successful finalization, commit the final answer with its snapshot, the success state, and a Timeline Tree publication event in one store transaction. Use the current finishing gate and perform this commit after child cleanup and end-hook decisions. Broadcast the stored event once after commit and before the terminal frame, without a second append. Chat sync can recover the card if the broadcast is lost. Verify that cancellation after staging and a failure at the final write leave no published card. Use the assistant message ID and run attempt to distinguish repeated turns in one session, since the engine can reuse a root execution ID. Replay through the existing chat sync and SSE refresh path. The written answer remains canonical for model history and for clients without a renderer. Project the publish call to a bounded argument summary with its matching receipt and tool call ID in same-run model requests, later history, and compaction input. Verify that those requests omit the full staged payload and preserve provider-valid tool-call pairing.

Keep ownership of the session through finalization. The current exit path releases its live-run entry before writing terminal state, so publication needs an attempt-aware completion check or a finishing reservation that prevents a later turn from reusing the root ID during the commit. Cover this race with two sends to the same session at the completion boundary.

### Share components across agents

Expose a small catalog with summary, key metrics, comparison table, event list, source list, and an optional host-rendered link to the relevant Work entry. Agents select and compose components from the same catalog. Resolve the catalog and renderer by published version so new component types can be added centrally and older stored cards remain readable. The four initial fixtures exercise different combinations:

| Agent or workflow | Desktop and browser result |
| --- | --- |
| Deep Research | Findings, an evidence comparison, and a link to reviewer findings when a review was recorded. |
| Finance | Key metrics and a period comparison, with currency, units, and the data’s as-of time adjacent to the values. |
| Sports research | Result and event timeline, with live, scheduled, or final status and the supplied time zone or update time. |
| WhatsApp workflow | Conversation summary, pending items, and a copyable draft preview, using supplied message context. |

The renderer preserves units, source labels, status, and time metadata supplied with the result. For a fixture with missing or uncertain data, show the uncertainty or omit the affected value. Review state is optional across all these layouts. A Deep Research example in chat:

```text
Research findings
3 claims need stronger evidence

Claim                  Evidence status
Signing parties        Unconfirmed in the ledger
Purchase intent        Supported by saved evidence
Russian-oil stoppage   Completion unverified

Show evidence                            Open reviewer findings
```

Keep findings attributed to the agent. Derive review state from the engine’s persisted companion lifecycle and same-attempt identity. A completed child can still have material findings. Show only resolved same-session references to the actual Work entry. Evidence excerpts are display text, with no automatic URL fetch or local file access.

Validate in Go at the capability boundary and recheck at the UI boundary before mounting. Reject unknown components and properties, unresolved or cyclic references, excessive depth or data size, active content, remote catalogs, functions, and model-supplied actions. The Svelte feature renders approved components with Karta’s existing design tokens and host-owned expand, filter, and Work navigation. Give tables a narrow-width reading mode and provide accessible names, focus handling, and reduced-motion behavior. Keep disclosure state local to the view.

### Keep WhatsApp delivery at the channel boundary

First-release WhatsApp support means a local preview in Karta using supplied context. Connector onboarding, message retrieval, recipient selection, outbound delivery, and inbound callbacks belong to a separate channel proposal. A future connector can consume the written answer and project supported parts of the saved result to WhatsApp’s native message formats. Rich components with no channel equivalent degrade to text. WhatsApp credentials, recipient permissions, send confirmation, and retry deduplication belong to that connector. Rendering or replaying a saved result never initiates delivery. [Karta channel boundary (`../../../docs/design-docs/founding-brief.md`) · [WhatsApp interactive messages](https://developers.facebook.com/docs/whatsapp/guides/interactive-messages)

## Risks / Trade-offs

- **Valid output rate** — Run all four matched, replayable fixtures on a configured cloud model and a local model. Record first-pass validity, total model calls, prompt and completion tokens, completion latency, and whether the written answer preserves the result for a text-only client. Compare the same card and task in both encodings. Use synthetic inputs and the configured provider path.
- **Misleading review badges** — Include missing, failed, forged, and cross-session review references in fixtures. Use actual stored child completion to show the review link. Treat the companion’s findings as findings.
- **Replay and interruption** — Cover duplicate events, multiple turns on the same root execution, retry, session switches, cancellation after staging, persistence failure, and reopening old transcripts.
- **Desktop cost** — Check the read-only catalog in Chromium and Wails WebKitGTK using the embedded bundle. Confirm the disabled path adds no model prompt overhead and loads no generated view code until needed.

## Migration Plan

1. Validate the four sample results in both encodings and build the shared Svelte proof with mocked data.
2. Add the opt-in and contract types, then wire root publication, persistence, and renderer.
3. Make the setting available to ward agents after parity and provenance checks. Turning it off stops new publication and leaves already-published results readable.

## Finalization after staging

The first approved card closes publication for that run. The driver finishes the current tool-call batch, then reuses its tool-free final-answer request. It skips the step-budget checkpoint, respects the model-call limit, and keeps cancellation available until the answer arrives. An empty or failed answer leaves no published card.

## Format comparison

Four synthetic fixtures asked for the same single Summary block in each format. Each cell below records validity, prompt tokens, completion tokens, and elapsed seconds. Each case made one request with temperature zero and thinking disabled. The OpenUI Lang responses were parsed with `@openuidev/lang-core@1.3.0`. The JSON responses used the Karta draft shape that the daemon compiles to A2UI.

| Model | Fixture | OpenUI Lang | Karta JSON draft |
| --- | --- | --- | --- |
| Llama 3.2 3B | Research | Fail · 73 · 56 · 4.27 | Pass · 82 · 59 · 3.69 |
| Llama 3.2 3B | Finance | Fail · 79 · 38 · 4.01 | Fail · 88 · 43 · 4.37 |
| Llama 3.2 3B | Sports | Fail · 72 · 41 · 3.53 | Pass · 81 · 25 · 0.97 |
| Llama 3.2 3B | WhatsApp draft | Fail · 74 · 20 · 1.05 | Pass · 83 · 21 · 0.72 |
| GLM 5.3 | Research | Pass · 61 · 44 · 0.92 | Pass · 70 · 39 · 0.68 |
| GLM 5.3 | Finance | Pass · 67 · 60 · 1.05 | Pass · 76 · 60 · 1.11 |
| GLM 5.3 | Sports | Pass · 60 · 49 · 1.21 | Pass · 69 · 52 · 1.23 |
| GLM 5.3 | WhatsApp draft | Pass · 62 · 32 · 1.67 | Pass · 71 · 26 · 1.25 |

Each layout also compiled to a valid `createSurface` message against the upstream A2UI 1.0 schema pinned at `3ffa7d47d6b3877e06dc3c2a1047664e962a21e1` and the installed Karta catalog. The format sample measures first-pass validity for these prompts only. The product conformance fixture separately checks that an agent writes a complete answer alongside its card. [A2UI v1.0 schemas](https://a2ui.org/specification/v1.0/schemas/)

## Visual blocks

The v2 catalog adds numeric charts, raster images, and a fixed sticker set. Existing v1 cards retain their original catalog. The chart renderer shows a values table alongside the plot. An image draft refers to a single PNG or JPEG in the active ward's `.attachments` folder. The engine normalizes the image, strips the attachment name from the public card, and commits the image bytes with the final reply. Clients request only the reply's own saved image. Annotations appear as numbered markers and a text list with a full-size view of the unmarked image.

## Research evidence and recall

When users ask to compare photos, the agent can stage up to four verified images together, one block per pictured option. The publication example uses the real direct command shape. Missing or unverifiable photos stay identified in the text rather than being replaced by lookalikes.

Work associates an automatic Alaya recall notice with the turn that prepared the prompt. The notice shows counts or an outcome, without the query or recalled contents. A recall count indicates context supplied to the model. It does not establish that the model relied on the context in its final answer.

## Quick Chat and image galleries

Each Quick Chat exchange owns one card publisher behind its existing Bash facade. The first accepted card advances the exchange to a tool-free answer, and the closing transaction saves the text, snapshot, images and publication together. Quick Chat can compose installed blocks directly. An image comes from the active ward's pinned attachments or, while unhosted, from the Quick Chat workspace's attachments. The renderer groups adjacent image blocks without changing their replay data and uses the existing full-size image viewer for the active slide.
