---
id: openspec.changes.archive.2026-12-15-reskin-workspace-and-parameterize-brand.proposal
title: Reskin workspace and parameterize brand — proposal
type: change
area: openspec
status: archived
summary: The current workspace has the required chat and agent workflows, but its visual hierarchy gives navigation, conversation, and generated results similar weight.
tags: [openspec, providers, chat, contract]
updated: 2026-12-19
---
# Proposal

## Why

The current workspace has the required chat and agent workflows, but its visual hierarchy gives navigation, conversation, and generated results similar weight. The approved design gives each a distinct surface and makes saved results easy to find. Karta is the current working name. A future public rebrand needs one repeatable command for the user-facing name and assets.

## What Changes

- Reskin the web app and Wails desktop app to match the [approved reference](mockup/approved-reference.png). Use its green-black navigation, warm reading surface, ultramarine result header, comparison typography, and quiet Work panel. Keep operating-system window controls native.
- Use the [functional mockup](mockup/desktop.png) to place controls omitted from the original illustration. Retain the model picker, conversation actions, panel toggles, composer actions, agent status and configuration, Work and Context tabs, and current navigation and shortcuts.
- Ship the new appearance as the signature theme with light and dark variants, shared between browser and desktop. Keep saved theme choices and High Contrast available. Give future themes independent surface and result roles.
- Add one repository command that validates a brand manifest and updates all owned user-facing identity outputs. Keep Karta as the supplied brand until a replacement is provided. Existing app identity, storage, and protocol names remain compatible.

## Capabilities

### New Capabilities

- `workspace-signature-theme` gives both clients a shared reference appearance and preserves all workspace interactions.
- `rebrand-product-presentation` provides a repeatable one-command rename and icon refresh with compatibility checks.

### Modified Capabilities

None. Generated card formats, chat behavior, and provider routing retain their current contracts. The layout preferences contract accepts a 255 px inspector so the reference fits without discarding saved widths.

## Impact

- Svelte workspace, shared style registry, Appearance settings, reusable result components, and visual regression tests.
- Wails title and startup display, user-facing desktop package metadata, web document metadata and install assets, and current product copy.
- Repository build tooling and generated presentation resources. The rebrand command does not require a network connection, credentials, data migration, or modification of per-user state.
