---
id: openspec.changes.archive.2026-12-18-complete-connector-ux-and-resume.tasks
title: Complete connector ux and resume — tasks
type: change
area: openspec
status: archived
summary: - [x] Add metadata, reviewed README projection and safe configuration validation with generated contracts.
tags: [openspec, connector, providers, contract]
updated: 2026-12-19
---
# Delivered work

- [x] Add metadata, reviewed README projection and safe configuration validation with generated contracts.
- [x] Add account registration, scoped association, app/launch lifecycle and compatible package versions.
- [x] Implement default-reviewed activation, compact workspace navigation, shared tabs and contextual mobile approval.
- [x] Implement execution-bound connector discovery and direct Karta invocation through the existing ledger.
- [x] Separate durable enabled intent from fresh managed worker generation and credential ownership.
- [x] Implement bounded startup recovery, durable Disable, app pause/resume, mobile temporary starts and recovery mode.
- [x] Verify connector unit/race tests, native WebKit, browser tests, and real product clean and abrupt restart with Echo. Verify live Echo automatically returns Ready after an application restart.
- [x] Complete read-only review and resolve reported findings. Run architecture, lint, hygiene, daemon and product conformance and relevant tests. The combined verification hit the operating system's inotify instance limit in unrelated boot/catalog tests. Those tests passed individually, and the remaining gates passed separately.
- [x] Record implementation and remaining provider profiles, development documentation, and canonical specification updates.

The combined task verification was not green in a single invocation because of the machine's file-watcher limit. Live provider approval and an unqualified platform runtime remain outside this completed implementation.
