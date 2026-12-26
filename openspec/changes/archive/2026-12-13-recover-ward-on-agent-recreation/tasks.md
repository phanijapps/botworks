---
id: openspec.changes.archive.2026-12-13-recover-ward-on-agent-recreation.tasks
title: Recover ward on agent recreation — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Add the setup inspection and commit contract in OpenAPI, regenerate Go and TypeScript bindings, and verify typed results for each recovery action and conflict.
tags: [openspec, wards, prompts, contract]
updated: 2026-12-14
---
# Tasks

## 1. Contract and recovery logic

- [x] 1.1 Add the setup inspection and commit contract in OpenAPI, regenerate Go and TypeScript bindings, and verify typed results for each recovery action and conflict.
- [x] 1.2 Implement ward inspection and the reuse, relink, initialize, and recreate paths. Test a missing registered folder, a deleted manifest with an intact ward, an occupied path, and protected identities.
- [x] 1.3 Implement confirmed runtime replacement and recoverable setup commit. Test existing prompts, shared wards, active runs, locality preservation, cancellation, stale confirmations, and failure and retry across manifest and registry writes. Update the relevant repository and package rules.

## 2. Wizard and integration

- [x] 2.1 Show resolved locations, recovery choices, and explicit confirmation in New Agent while preserving the definition draft. Verify the reported scenario and the other folder states through the wizard, including locality enforcement on pre-commit AI drafting and cache eviction after relinking.
- [x] 2.2 Run the impacted ward and daemon tests, contract conformance, frontend tests, and desktop checks. Review the change and run `task verify` before closing it.
