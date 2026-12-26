---
id: openspec.changes.archive.2026-12-16-unify-agent-prompt-authoring.tasks
title: Unify agent prompt authoring — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Define the preview, additive update patch, nested Soul alias rules, and new drafting sections in contracts/openapi.yaml.
tags: [openspec, memory, wards, prompts]
updated: 2026-12-19
---
# Tasks

## 1. Contract and authoring inputs

- [x] 1.1 Define the preview, additive update patch, nested Soul alias rules, and new drafting sections in `contracts/openapi.yaml`. Regenerate the Go and TypeScript bindings.
- [x] 1.2 Share normalization, section limits, and presence-aware prompt patches across preview and mutations. Preserve description and Goal as distinct values, including matching values and explicit clears. Cover both update shapes and seeded non-default kinds with omit versus clear.

## 2. Compiler and daemon

- [x] 2.1 Reuse the Eino-free authored formatter and unify persona resolution. Retain section order, Markdown bytes, legacy instructions, and runtime context placement. Apply one outer-whitespace rule and preserve interior and stored bytes.
- [x] 2.2 Implement the read-only preview with consistent saved revisions, source classification, bounded inputs, typed errors, and no provider or filesystem mutations. Keep existing create and update persistence paths. Expose explicit source identity from the ward seam, issue the separate legacy source revision, and validate it before explicit writes to the verified target.
- [x] 2.3 Add `operating_instructions.soul` to the strict YAML loader and canonical writer. Keep reading revisioned Soul, reject mixed definitions, and migrate on a revision-checked effective prompt edit or an actual old-style Soul change, with atomic publication. Keep the original referenced file intact. Classify guided setup before normalizing the legacy top-level Soul alias.
- [x] 2.4 Route named chat, scheduled goals, and eligible delegation through the same compiler. Keep root-only kind preflight separate from delegated persona resolution. Keep unnamed Quick Chat and current tool, memory, and policy behavior.
- [x] 2.5 Extend existing explicit model drafting for the added sections. Cover rejection before provider calls, changed ward fingerprints, malformed or oversized replies, and outdated suggestions.

## 3. Frontend

- [x] 3.1 Use a shared fragment catalog in Create and Configure. Add the missing Create fields, both Markdown import controls in both flows, the explicit Purpose-to-Goal action, and per-section drafting.
- [x] 3.2 Use the daemon preview in both flows. Show source labels, and handle pending, stale, failed, and empty results. Retire the handwritten YAML projection.
- [x] 3.3 Verify navigation, keyboard access, source and ward conflict handling, retry, clipboard behavior, and state preservation across steps and pages.

## 4. Verification and documentation

- [x] 4.1 Round-trip inline Identity and Soul, including CRLF, BOM, and terminal newlines. Cover settings-only save, unchanged old-client readback, old sidecar read, successful conversion, explicit reset of a Soul-only definition, stale external edits, mixed-format and duplicate JSON rejection, and failed manifest write. Verify moving the original imported files has no effect. Compare preview text with the authored block in captured chat, scheduled, and delegated model requests. Cover custom, inherited, absent, and invalid Soul sources, empty fields, legacy inline and ward-backed paths, pinned in-flight inputs, and leading or trailing whitespace around a Soul-only or legacy-only block.
- [x] 4.2 Exercise the generated client against the product for incomplete Create preview, Configure partial updates, external edits and stale revisions, recreate and relink, and preview with no writes or provider calls. Test legacy ward-backed setup with top-level Soul and authored setup with nested Soul. Verify shared ward instructions appear once. Test externally edited and switched legacy sources and a relocated ward, including an empty dedicated file switching to shared fallback with the same bytes.
- [x] 4.3 Validate the affected frontend in Chromium and Wails WebKit. Update the product documentation and run the applicable generation, build, lint, conformance, and `task verify` checks.
