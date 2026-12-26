---
id: openspec.changes.archive.2026-12-13-recover-ward-on-agent-recreation.design
title: Recover ward on agent recreation — design
type: change
area: openspec
status: archived
summary: For image-analyzer, ~/.zbot/agents/image-analyzer.yaml is absent.
tags: [openspec, memory, wards, skills]
updated: 2026-12-14
---
# Design

## Verified cause

For `image-analyzer`, `~/.zbot/agents/image-analyzer.yaml` is absent. `~/.zbot/config/wards.yaml` still registers that name at `~/Documents/wards/image-analyzer`, and that folder is absent. The delete-agent handler removes only the manifest. During creation the wizard calls `RegisterWard` in create mode before sending the agent definition. The same-name registration is accepted as a retry only if the recorded path and on-disk `.zbot/ward-id` still match. An absent folder fails that check and produces the reported conflict. The vault already represents this state as orphaned.

A second collision exists even when the registered folder is healthy. The agent creation prompt writer rejects a different existing `SYSTEM_INSTRUCTIONS.md` on create. Folder adoption and successful location resolution alone cannot make recreation work in this case.

## Recovery choices

| State | Wizard action |
| --- | --- |
| No registry entry and no folder | Create the ward and agent as today. |
| Registered folder missing | Offer **Recreate ward folder** at the recorded path with the same ward ID and fresh runtime files. Offer **Relink moved folder** using the existing identity check. |
| Existing folder without runtime files | Offer **Initialize this folder**. For a registered path with missing identity, explicitly confirm reconnecting that folder before restoring the recorded ID. |
| Existing folder with reusable runtime files | Offer **Keep ward files** by default. Use the saved system instructions for the recreated agent and seed only missing runtime files. Tell the user that the agent will use those saved instructions and preserve any unsaved draft while they decide. |
| Existing folder with a replaceable runtime directory | Offer **Replace ward runtime files** as a separate action that shows the exact `<ward>/.zbot/` path. Confirm replacement of all contents before commit. |
| A different ward owns the path, a healthy same-name ward lives elsewhere, or the identity is unsafe | Stop on the conflicting destination and offer the healthy registered ward, a valid relink, or another name or location as applicable. |

The wizard shows the decision after the user chooses a location and before saving the definition. Recovery status comes from the daemon so it can distinguish a missing folder from an occupied path, a missing identity marker, or a mismatched ward ID. Use an inline state for ordinary recovery and a dedicated confirmation only for a destructive replacement. In a busy or shared ward, keep reuse available as supported by existing agent rules and withhold replacement while another agent is bound or a run holds the lease.

Example confirmation copy

> Replace all Karta files in `~/Documents/wards/image-analyzer/.zbot/`? This replaces the entire directory, including system instructions, MEMORY.md, daily history, skills, config.yaml, and other files inside it. Karta carries the known model policy into the new config. Files elsewhere in the ward and conversations stored by Karta will remain.

Use **Keep ward files** or **Cancel** as the safe action. The built-in ward marker is written into the fresh directory using the existing ward ID. A reset of `<ward>/.zbot/` never targets the global `~/.zbot/` home. Alaya records and stored chat sessions use separate storage. Existing sessions retain their ward association. A saved default agent for another ward agent must pass existing assignment checks.

## Model policy

The ward’s `.zbot/config.yaml` carries locality and model routing. The current locality reader treats a missing file as unrestricted, so replacing the directory with an empty config could relax a local-only ward. Seed the fresh config with the known locality and routing. If a registered folder is unavailable or its policy cannot be read, initialize the recovered ward as local-only until the user makes an explicit locality choice. Ordinary new wards keep their current defaults.

Before model-assisted drafting, resolve the selected saved ward or validated pending adopt or relink path. The current wizard sends the ward only after registration even though drafting is available earlier. Reuse the draft endpoint’s locality checks for a registered ward or `adopt_path` when appropriate, and bind the decision to the inspected recovery destination. Unresolved recovery policy permits manual drafting and blocks remote drafting. A known local-only policy permits AI drafting only with a verified local model.

## Contract and commit

Add contract-first inspection and commit operations for the wizard. Inspection is read-only and returns the resolved path, state, and allowed actions without returning the contents of existing runtime files. The commit request carries the inspected destination and explicitly chosen action. Bind destructive confirmation to the observed identity and directory contents. If either changes before commit, require a fresh inspection and confirmation.

Run commit under the existing ward mutation admission gate and serialize the agent registry check with relevant writers. Validate the agent name, default assignment, and instructions before creating a folder or staging a replacement. Reuse the product vault’s path and identity checks, including rejection of daemon-home paths, overlapping wards, and unsafe links. Keep path resolution in the product and expose only the narrow domain seam the daemon needs.

Publish the new runtime from a staged directory on the same filesystem. Keep the old runtime recoverable until the agent manifest and ward registration are committed. Persist enough operation state to recover from interruption between the filesystem and manifest writes. Roll back a failed commit, and make a retry with the same operation identity return the committed result. After a successful relink, evict the cached research and Quick Chat ward hosts through the same path used by the relocation handler before releasing the mutation gate. Existing create, adopt, relink, and agent-delete callers retain their current contract.

## Scope and verification

The normal delete action remains manifest-only. Implementation updates the repository and package rules for the narrow, user-confirmed runtime replacement within a ward. No general vault deletion or global agent home reset is part of this change. Verify the orphaned live-case shape using a disposable fixture, alongside occupied locations, shared wards, unsafe identities, failed writes, interrupted setup, and an ambiguous retry.
