---
id: docs.architecture.design.shared-agent-skills-proposal
title: Shared Agent Skills
type: design
area: architecture
status: active
summary: The proposal for shared Agent Skills: a read-only source at ~/.agents/skills, its precedence under managed skills and its guardrails.
tags: [reference, wards, skills, prompts, session, frontend]
updated: 2026-12-20
---
# Shared Agent Skills

Status: implemented. Botworks should discover the existing OS user's Agent Skills library at `~/.agents/skills` and let agents use compatible skills in place, including their adjacent references and scripts. The operator can enable or disable this source in Settings. The existing Botworks-managed skill library remains the write destination.

## Findings

The actual registry scanner, `registry.ScanSkillDir`, accepts all 43 current shared skill directories with zero load errors. The managed library has 13 accepted skills and no overlapping frontmatter names. Enabling the source would therefore make 56 distinct global skills available in this installation, before ward-specific skills. This verifies loader compatibility. Individual skills may require host-specific tools, instructions or runtimes.

There are three relevant paths today.

- The registry loads one writable skill directory and watches it. The Skills library, detail API, composer slash suggestions and onboarding installation checks use that registry.
- The daemon builds the derived skill index at boot and scans the user's directory and active ward afresh for each run. This supplies the model's prompt, `karta skill list` and `karta skill search`.
- The ward host builds its own ward-specific packet and already removes skills shadowed by explicitly managed skills.

Adding a second directory to only one of these paths leaves inconsistent discovery and can make the management API edit or delete a shared file. The current update and delete methods act on the loaded skill's directory, so read-only enforcement belongs in the registry itself.

## Decisions to implement

| Source | Role | Priority |
| --- | --- | --- |
| `~/.zbot/skills` | Botworks-managed, writable | 1 |
| Active ward's `.zbot/skills`, then legacy `.agents/skills` | Existing ward skill policy | 2 |
| `~/.agents/skills` | Shared user library, read-only through Botworks management | 3 |

The managed skill wins existing conflicts. An unrelated shared skill cannot replace a skill specific to the active ward. Global library and slash suggestions include managed and shared entries, while session discovery respects the active ward. Resolve duplicate names using parsed frontmatter names, preserve deterministic ordering and show the winning source. A shadowed entry remains visible in source diagnostics; removing the winner reveals the next eligible entry. Preserve `disable-model-invocation`.

### Operator experience

Add one **Use shared Agent Skills** setting under Skills in the existing Settings surface, with the resolved path and count. Enabled by default for the ordinary OS user's Botworks home. Isolated custom homes and test fixtures default off and can explicitly enable it. The daemon persists this choice in `config/skill-sources.json`; changing it refreshes the library and future run inventory. Missing directories are harmless and can be discovered when created later.

The Skills page uses its existing list and detail views with compact source labels, **Botworks** and **Shared**. Show the source directory and a read-only explanation for shared entries. Search and slash suggestions discover the same effective global inventory. Skills already provided by the enabled shared source count as available in first-run onboarding; installing a starter pack does not duplicate them. Disabling the source removes those entries from subsequent discovery.

### Files and model access

Use the same Agent Skills frontmatter parser, name rules, existing shell read path, and symlink policy for user-owned skill directories. Resolve the OS home with the existing home-resolution logic and keep the external root explicit. Handle symlink cycles, inaccessible paths and nonregular manifests without blocking the other source. Do not create or migrate the shared directory, write provenance into it, recursively copy skill packages or install dependencies. File edits and removals made by the owner appear in Botworks. The management update/delete handlers must reject shared entries before any filesystem mutation, including rename and symlink cases.

Skill discovery reads only the manifest. References and scripts remain at their original locations and execution uses the existing run authority and hook decisions. The existing semantic enrichment worker can send SKILL.md excerpts to a configured model in the background; exclude shared entries from this automatic enrichment. Their names and descriptions support local keyword search. Once enabled, ordinary agent use can include skill descriptions or selected instructions in the configured model's context according to current routing and local-only ward policy.

Record a narrow read-only external source exception in the repository constitution and document the local config choice. The derived index is stored under the existing daemon home.

## Sequential slices

| Slice | Work | Completion |
| --- | --- | --- |
| 1. Source resolution and config | Add a shared source option and resolve its path from the OS home, with ordinary/custom-home defaults and a contract-first settings control. | Missing root, disabled source and isolated profile behavior are deterministic. |
| 2. Registry | Extend the existing skill loader, reload and watcher to include the optional read-only root. Keep a single managed write directory. Preserve source metadata across list/detail APIs. | All 43 catalog entries appear; duplicate resolution, malformed files, watcher changes and protected mutations are tested. |
| 3. Runtime | Reuse the same source resolution and merge policy in boot indexing, per-run rows and ward packets. Exclude shared entries from background semantic enrichment. | Quick Chat, ward sessions, list/search, skill flags and collision cases agree. No background shared content egress. |
| 4. Product surfaces | Show source labels in Skills and slash suggestions, a clear toggle and count, and recognize shared skills during onboarding. Reuse existing UI controls and API. | Enable/disable, reload, manual discovery and starter-pack reuse work on desktop and mobile. |
| 5. Verify and release | Test with isolated fixture roots and the real configured shared library; review the diff and regenerate clients. Build and restart the product. | All relevant registry, daemon, engine, native and browser checks pass; operator can select a shared skill and a real run can read its original SKILL.md and bundled reference. |

No second skill engine, storage format or marketplace is required.
