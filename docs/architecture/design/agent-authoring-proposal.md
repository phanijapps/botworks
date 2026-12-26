---
id: docs.architecture.design.agent-authoring-proposal
title: Agent creation wizard and direct editor
type: design
area: architecture
status: active
summary: The proposal for creating and editing agents directly — the creation wizard and the editor — in place of the original Soul sidecar storage.
tags: [reference, memory, recall, wards, skills, prompts]
updated: 2026-12-19
---
# Agent creation wizard and direct editor

**Status** Implemented in the desktop and browser workspace. The
[shared prompt-authoring change](../../../openspec/changes/archive/2026-12-16-unify-agent-prompt-authoring/design.md)
supersedes the original Soul sidecar storage and browser preview described below.

The [design brief](agent-creation-and-soul.md) records the approved layout.
This proposal covers the behavior, saved configuration, runtime integration,
and acceptance checks for shipping it in Karta.

## Outcome

A new agent can be created from a short description or by writing each
section directly. An existing agent opens to a compact editor and can be
updated with one save. Users can bring their own `SOUL.md`, see how it fits
into the authored system prompt, and retain control over what a model drafts
and what Karta saves.

## Creation

Use the desktop and browser workspace pane for a nine-step flow.

| Page | Behavior |
| --- | --- |
| Ward | Start with the default location or choose a folder. Keep the existing inspection, relink, and replacement confirmation flow. An existing ward’s shared instructions remain intact unless the user explicitly confirms an eligible replacement. |
| Identity | Enter the display name and high-level goal. Preview the handle and allow changes before creation. Offer a name suggestion from the high-level goal. |
| Goal | Write the outcome the agent should achieve or generate a draft from the high-level goal. |
| Workflow | Write the sequence of work or generate it from the approved goal and earlier answers. |
| Guardrails | Write when the agent should ask, stop, or escalate, or generate a draft from the approved context. Runtime permissions and approval enforcement continue to come from Karta’s existing controls. |
| Soul | Paste, import, write, or draft a standalone `SOUL.md`. An empty field inherits the selected prompt kind’s persona behavior. |
| Verification | Optional. Write or generate the checks that should happen before an action or final answer, or skip the step. |
| Tools & memory | Explain that Bash is the engine tool and permitted MCP calls and skills are reached through the Karta CLI. Choose ward `MEMORY.md` alone or enable Alaya alongside it. Generative UI defaults to **on** and can be turned off before creation. |
| Review | Show the authored **System prompt preview** with the Soul first, followed by operating instructions. Show ward, memory, and Generative UI separately. **Create agent** commits the reviewed configuration. |

Generate uses the configured eligible model and only runs on request. Pass
the high-level goal and the earlier values needed for the requested section.
Show a candidate beside the current answer and require **Use draft** to
replace it. Back and forward navigation preserve edits. Discard stale
responses when the user changes the input or leaves the section. A failed
draft keeps the current text and offers retry. Manual entry stays available
when a model is missing or ineligible. Use the existing ward-locality check
before contacting a provider.

Keep Review’s scope explicit. The preview shows authored content. The engine
adds applicable ward rules, runtime policy, and context when preparing a run.
Show inherited content as a labeled source if it is available locally. Keep
provider credentials, recalled memories, and live tool inventories out of
the preview.

## Direct editing

- **Agent settings** opens first. Edit the agent name and purpose, toggle
  Alaya memory and Generative UI, and open the **Advanced settings** tab
  to change model, ward assignment, and runtime options. The handle remains
  stable. Ward `MEMORY.md` remains available with Alaya disabled.
- **Instructions** opens the Soul editor alongside an editable section list
  and a read-only compiled system prompt. Identity defines the role. Procedure
  gives standing rules. Workflow gives order. Tools & memory describes when
  to use available capabilities. Guardrails and optional Verification
  complete the instructions. The Soul editor accepts Markdown import.
- The compiled prompt also has an expanded reading view with a Copy action.
  It reflects current draft edits. The engine adds ward policy and
  session context at run time.
- **Save changes** commits edits across both pages together. Section changes
  preserve drafts. Leaving with unsaved changes requires confirmation.
  Opening Configure from chat returns to that conversation. Existing inline
  or ward-backed instructions remain available under Identity.
- Direct editing supports individual instruction sections on older agents.
  Guided setup still requires a goal, workflow, and guardrails. Purpose
  continues to supply the runtime goal for agents created with those
  fields linked. An existing distinct goal remains editable under Identity.

## Configuration and compatibility

1. Store authored personas as per-agent UTF-8 files under the managed agents
   directory at `~/.zbot/agents/<handle>/<revision>/SOUL.md`. The
   agent YAML selects the current revision. Publish the Markdown before
   changing that reference so a failed write preserves the previous Soul.
   Resolve the location from the validated handle. File import copies the Markdown into
   the draft without changing the source file. Distinguish absent custom
   Soul, replacement text, and explicit reset to inherited behavior.
2. Save goal, identity, procedure, workflow, tools and memory, guardrails,
   and verification as separate per-agent values with deterministic rendering. A custom Soul supplies the persona
   section once. Ward `SYSTEM_INSTRUCTIONS.md` and `MEMORY.md` remain
   shared. Existing legacy inline and ward-stored agent prompts retain their
   behavior. The direct editor shows their existing text and its source
   before the user chooses to add structured instructions alongside it.
3. Read the agent configuration and Soul as a run snapshot. Apply the new
   configuration on the next run and preserve the snapshot for an in-flight
   run. Use the same resolution for agent chats, scheduled agent runs, and
   delegation. Quick Chat without a named agent keeps its current persona
   behavior. Keep prompt ordering consistent with existing model, ward,
   hook, and tool policies.
4. Extend [OpenAPI](../../../contracts/openapi.yaml) first. Cover setup commit,
   agent detail and update, and per-section drafting through the existing
   draft route. Model partial updates so omitted fields hold their values
   and clearing a field is explicit. Include a configuration revision on
   edits so externally changed text can be recovered without silently
   overwriting it. Regenerate clients before editing handlers.
5. Reuse ward setup’s inspection, operation identifier, and recovery path.
   Commit agent metadata and persona together so a failure or retry cannot
   publish a partially configured agent. Ensure new per-agent instructions
   do not pass through the existing path that writes shared ward instructions.
   Apply the Generative UI default on the daemon’s guided setup path for new
   ward agents. An explicit off value wins, and legacy create calls keep
   their current omission behavior.

## Implementation and acceptance

1. **Contract and persistence.** Round-trip authored Markdown exactly and
   verify import, reset, legacy definitions, generation locality, stale edit
   conflicts, and recovery after a partial save. Verify explicit false,
   absent legacy configuration, and the new Generative UI default. Create
   two agents in an existing ward and confirm their individual edits
   preserve the ward’s files and each other’s configuration.
2. **Runtime prompt assembly.** Compare captured model requests for chat,
   scheduled runs, and delegation. In each, confirm the effective Soul and
   authored instructions appear once, the previous persona is inherited
   when appropriate, and tool exposure remains unchanged. Verify that a
   saved revision becomes active on the next run.
3. **Wizard and editor.** Exercise manual and generated drafts, backtracking,
   optional verification, failed saves, import, and editing from chat.
   Confirm the review uses the same authored formatter as the runtime.
   Verify keyboard focus, responsive layout, and edit navigation in Chromium
   and Wails WebKit. Run contract generation, the affected Go and frontend
   suites, product conformance, and `task verify`.
