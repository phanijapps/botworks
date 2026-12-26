---
id: openspec.changes.archive.2026-12-13-ward-lifecycle.design
title: Ward lifecycle — design
type: change
area: openspec
status: archived
summary: The session and agent reference stays the ward name.
tags: [openspec, wards, session, agent]
updated: 2026-12-14
---
# Design

The session and agent reference stays the ward name. The daemon tracks its stable ID and canonical path in `~/.zbot/config/wards.yaml`. The same ID lives in the folder at `.zbot/ward-id`. Karta adds its metadata to existing directories without replacing their files.

Ward locations is available from Agents. A registered folder with a missing or mismatched marker is shown as missing. Relink verifies the original marker before updating the registered path. An in-app move uses an unoccupied path on the same filesystem. Cross-drive moves can be done in the file manager and relinked in Karta. Open sessions keep their ward reference in either case.
