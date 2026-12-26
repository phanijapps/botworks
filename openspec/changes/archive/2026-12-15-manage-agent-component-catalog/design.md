---
id: openspec.changes.archive.2026-12-15-manage-agent-component-catalog.design
title: Manage agent component catalog — design
type: change
area: openspec
status: archived
summary: Karta’s Generative UI proposal adds a small A2UI catalog, final-answer snapshots, and native Svelte rendering.
tags: [openspec, wards, providers, chat]
updated: 2026-12-19
---
# Design

## Context

Karta’s Generative UI proposal adds a small A2UI catalog, final-answer snapshots, and native Svelte rendering. This design builds on that catalog. An agent can already decide when a UI helps. The operator needs a way to give agents reusable names and defaults without authoring a new renderer.

## Goals / Non-Goals

Support workspace operators who add, test, share, and revise layouts across their agents. Use the existing Settings shell and the same result renderer as chat. Let the operator assemble installed blocks and typed data fields. Custom rendering code, scripts, new action handlers, live channel delivery, and marketplace installation are separate work.

## Decisions

### Settings → Components

Use the existing Karta desktop settings style. The library lists component names, availability, and draft or published state. Selecting a row opens its details and example. **New layout** and **Duplicate** both lead into the same editor. Published layouts open read-only until the operator chooses **Edit**. Built-in items can be duplicated, and user-defined items can be retired.

```text
Settings      Components                               New layout
              Search layouts

              Portfolio Snapshot       Finance          Published
              Match Recap              Sports Research  Published
              Message Draft            All agents       Draft
              Research Brief           Built-in         Duplicate

              ‹ Components   Portfolio Snapshot         Publish update
              Layout                                     Preview
              Add block                                  Portfolio Snapshot
              1 Summary                                  As of 14 Dec · USD
              2 Key metrics                              Total value    $24,120
              3 Holdings table                           Holding        Change
              4 Source notes                             Example fund   +2.1%

              Available to   Finance                     Sample values
```

The editor opens in the same Settings content area. At desktop widths the ordered block list and chat preview sit side by side. At narrow widths, Layout and Preview switch with a segmented control. Reorder uses labelled up and down controls that work with keyboard and pointer. Block configuration opens inline. A missing required value is reported on that field and in a short status message. Use Karta’s existing typography, focus rings, dialog sizing, and theme tokens.

### Build, preview, publish

1. Choose blank or duplicate. Set a name and describe in one sentence when an agent should use the layout.
2. Add and order installed blocks. Bind each block to named typed inputs or a fixed label. A table binds to a bounded row list and names the columns it displays. A metric can also bind units and its as-of time.
3. Fill sample values and preview the result. Preview uses the production renderer and deterministic sample data. Drafts, preview data, and validation errors stay out of provider requests.
4. Choose all eligible ward agents or select particular agents, then publish the revision. The list shows who can use it. A fresh agent run can choose the named layout when it fits its task.

Keep drafts separate from published versions. The operator can leave an unpublished draft and revisit it. A stale publish shows which version changed and offers Reload published or Keep editing draft. Retirement explains that future runs lose access and historical cards still open. Keep the authored layout and its preview when a create or publish call fails.

### Publish through the daemon

Use daemon-owned data under `~/.zbot/config/ui-components/` and generated API bindings. Store the working draft and immutable published revisions separately. Allocate stable layout identifiers, validate against Karta’s installed catalog, and atomically move the current published pointer with an expected-revision check. Surface invalid persisted definitions and retain the last valid published data when it is available. No runtime package install or arbitrary code is necessary to publish a layout.

Build the offered catalog in run preparation by intersecting the agent’s Generative UI setting, the layout’s availability, and the host’s catalog bounds. Pin the offered definitions for the run and enforce the same list at publication. The model sees the eligible names, guidance, and input fields and can return a layout ID with values. Karta assigns the revision and expands the layout into the existing typed A2UI snapshot. Validate inputs and the expanded result with the same limits as normal cards. Retain the expanded snapshot with the answer so replay requires neither an agent call nor a lookup of today’s layout.

Selected-agent grants refer to a durable registration identity. Keep the identity through ordinary configuration edits and assign a fresh one on recreation, even when the name is reused. Revoked or unresolvable identities provide no access. Display unavailable selections in the editor until the operator replaces or removes them. Workspace-wide layouts remain available to any eligible agent.

Allow typed bindings and fixed display values. Reject unregistered renderers, callable expressions, remote assets, nested layout references, malformed inputs, and unsafe data. Records identify the layout revision but contain no generated executable code.

## Risks / Trade-offs

- **Catalog growth** — Bound names, descriptions, blocks, fields, rows, and total advertised bytes. Test that overflowed layouts cannot be published by a model guessing their IDs.
- **Publishing races** — Use expected revisions and test publishing, scoping, or retiring during an active run and from two windows.
- **Preview parity** — Use the same expansion and render rules for preview and committed cards. Check both theme schemes, keyboard ordering, missing data, and narrow results.
- **Upgrade and replay** — Preserve older snapshot versions through renderer upgrades. When an older profile is unavailable, keep the written answer readable and provide a clear card-unavailable state.

## Migration Plan

Land the base Generative UI capability first. Seed the library with example layouts for research, finance, sports, and WhatsApp draft previews. Keep the new authoring path off existing agents until an operator opts the agent in. Stop for design review before implementation.

## Visual layout inputs

Chart blocks bind a named object containing numeric series. Image blocks bind an attachment filename, alternative text, and optional annotations at run time. Sticker blocks bind an installed sticker ID. Settings uses the shared renderer with sample data and the bundled preview image.
