---
id: docs.architecture.design.agent-creation-and-soul
title: Agent creation, editing, and Soul
type: design
area: architecture
status: active
summary: Approved mockup direction for Karta’s existing workspace pane on desktop and web.
tags: [reference, memory, wards, skills, prompts, chat]
updated: 2026-12-19
---
# Agent creation, editing, and Soul

Approved mockup direction for Karta’s existing workspace pane on desktop and
web. See the [implementation proposal](agent-authoring-proposal.md) for
configuration, compatibility, and acceptance checks.

## The screen

Use a guided wizard for creation and a direct editor for existing agents.
Give the writing area most of the width, put navigation on the left, and
show a compact summary on the right. **Soul is the agent’s persona, authored in its own
`SOUL.md` file.** The wizard keeps the agent’s goals, workflow, guardrails,
and optional verification in its operating instructions. The summary
shows the display name, handle, ward, and earlier answers used in
the current draft. At narrow widths, the summary moves below the editor
and the section navigation sits above it.

```text
New agent                                                 Step 4 of 9

  Ward            Set the workflow                Used in this step
  Identity                                         Project Notes
  Goal            Workflow    [Generate draft]    $project-notes
  Workflow        ┌────────────────────────────┐   Ward · project-notes
  Guardrails      │ 1. Find the source notes.  │
  Soul            │ 2. Verify decision dates.  │   High-level goal
  Verification    │ 3. Summarize what changed. │   Keep notes accurate.
  Tools & memory  └────────────────────────────┘
  Review
                                                   Goal
                                                   Make decisions easy to find.
                  [Back]                              [Continue]
```

Show one **System prompt preview** on Review, with the contents of
`SOUL.md` followed by the operating instructions. Soul remains a separate
source file, and the preview identifies its source. Preserve headings,
lists, line breaks, and original text when a user pastes or imports a Soul.
Label the review as a preview of the authored prompt because the engine
adds runtime guidance when the agent runs.

## Create and edit

- **New agent** opens a full workspace page. Start with **Ward**, with a
  default location and an option to choose a folder. Preserve inspection,
  relinking, and confirmation for any operation that replaces runtime files.
  Continue to **Identity** for the display name, handle, and high-level goal.
  Then guide the user through **Goal**, **Workflow**, **Guardrails**, and
  **Soul**. **Verification** is optional and has a skip action.
  Review **Tools & memory** before **Review** and **Create agent**.
- **Edit agent** opens directly to **Overview**, with the display name and
  goal editable in place. Workflow, guardrails, verification, and prompt
  preview are available through disclosures. Two sibling sections expose the
  **Soul** file and **Settings**. There are no wizard steps to replay. Keep
  draft edits when switching sections, and use one **Save changes** action.
  Editing from chat retains the return path to the originating conversation.
- **Write or generate** is available on the instruction pages. Generate a proposed
  draft from the high-level goal and earlier answers. The user can accept or
  dismiss it, and edits to earlier answers become context for the next
  generation. Existing answers stay in place until the user accepts a
  replacement. The mock uses local, deterministic drafts. A real generator
  would use the configured eligible model when explicitly requested.
- **Tools & memory** explains that Bash is the engine tool. MCP and skills
  are available through the Karta CLI in Bash, subject to existing access
  settings. Choose ward `MEMORY.md` alone or enable Alaya as well. Shared ward
  `MEMORY.md` remains available with Alaya enabled.
- **Generative UI** sits under **Replies** on the **Tools & memory** page.
  It exposes the existing per-agent opt-in for generated result cards on
  eligible replies. New agents default to on, and editing preserves the
  saved choice. The mock shows an example card when enabled and displays
  the setting on Review alongside tools and memory.
- **Guardrails** describe when the agent should stop, ask for approval, or
  escalate. Karta's existing permissions and policy enforcement continue to
  control what actions are actually available.
- **Soul** has one Markdown field. Import an existing `SOUL.md`, paste its
  contents, or write it directly. **Draft Soul** can suggest a whole
  persona document. Saving the Soul leaves operating instructions intact,
  and importing a Soul leaves the existing source file in place.
- **Ward** shows the location and shared instructions, with their source and
  shared scope visible. Preserve legacy agent instructions in the
  instructions editor. Any conversion to the new format needs an explicit review
  and save. Put YAML and prompt inspection under **View configuration**.

## Runtime decisions to verify before implementation

Karta already supports a persona Soul in its prompt kinds. Store a local
`SOUL.md` for the individual agent so two agents in one ward can have
different personas. A saved custom Soul should supply the agent’s identity
once in the effective prompt, alongside separate operating instructions. Existing
agents without a custom Soul retain their current prompt assembly. Show ward
rules and agent Soul as separate sources. Ward rules continue to govern work
inside that ward, and tool access and model locality stay governed by their
existing controls.

Check that the effective Soul reaches ordinary agent chat, delegated runs,
and scheduled runs for the same agent. Apply a saved change on the next run
while the current run continues with its starting configuration. Verify that
creating an agent in a ward with saved instructions preserves those files
and that editing one agent’s Soul leaves its ward peers unchanged.
