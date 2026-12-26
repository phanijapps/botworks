---
id: docs.architecture.design.first-run-setup-proposal
title: First-run setup proposal
type: design
area: architecture
status: active
summary: Use one centered setup surface inside the existing desktop and browser shell.
tags: [reference, wards, skills, prompts, providers, chat]
updated: 2026-12-20
---
# First-run setup proposal

Status: approved mockup and implemented journey. Audience: a first-time Botworks user with basic AI chat experience and no expectation of configuring an agent framework. Use the existing [Botworks visual reference](../../reference/botworks-reference/README.md), [product context](../../product/product.md) and Operate-mode onboarding guidance. The goal is a named personal assistant with a working chat model and a curated productivity starter pack, followed by a real first task.

## The journey

Use one centered setup surface inside the existing desktop and browser shell. A brief header contains the Botworks mark, progress and Skip setup. A single primary action advances each step. On a phone use one full-width column and a reachable bottom action. Existing theme, typography, control sizes and native window affordances carry forward.

| Step | Screen | User action |
| --- | --- | --- |
| 1 | Sign in with your Provider | Pick an existing verified chat model, sign in with ChatGPT where available, connect an existing local model service such as Ollama, or use an online API-key provider. Test the connection and choose a recommended chat model. Put service URLs and provider names under Advanced. |
| 2 | Make it yours | Give the assistant a display name (suggest My Assistant), enter the user's preferred name, role, interests and working preferences. All personal fields are optional. Preview the resulting introduction and the default Personal workspace. |
| 3 | Give your assistant skills | Five recommended collections with one sentence each explaining the outcome. An additional personal organization collection is optional. Expand any collection to choose individual skills. Show installed/ready, available to add, or needs local setup. Review the selected starter pack and choose Create my assistant. |
| 4 | Start working | Open the real agent chat with a short welcome, the selected model and relevant sample actions. A chosen prompt fills the composer. The user sends it normally, sees the answer and, where appropriate, opens a published artifact. |

The first three screens are setup. Step four is the actual workspace. No extra welcome carousel or mandatory tutorial. Back and Skip setup are always available except during an admitted write. Existing configured installations enter their normal workspace and can start or resume the setup through Settings. A skipped setup does not erase anything.

Example first tasks: summarize a sample meeting with action items, outline a product idea, create an HTML prototype, prepare a short slide deck, or research a question. Provide synthetic meeting notes for the sample so a first-time user need not supply a private document. Use a normal message and artifact publication, with no simulated result.

## Connection and personal data

Reuse ModelConnection, ChatGPTAuthorization, provider CRUD/refresh, chat-capability classification and the searchable model picker. Start from a known available provider if one exists. A model returned by discovery is not proof that inference works, so the first sent message has a clear retry route if inference fails. Unverified models are presented explicitly. The user can leave and finish provider setup from Settings. Mobile setup respects host-only provider/account management and tells the user to finish any required authorization at the host.

Reuse AgentForm's form rules, agent prompt compiler, and the inspect/commit agent setup API. Generate a unique safe internal identifier from the display name and use the existing vault's default location to create a dedicated Personal workspace. Show the actual location in a review disclosure. Never replace an existing workspace or agent during onboarding; offer an existing eligible assistant or a unique name on collision. The selected model becomes the assistant's pinned model. Use a short deterministic default goal, workflow and guardrails rather than an extra paid model completion during setup.

The confirmed personal fields are preferred name, role, interests and working preferences. Represent them as bounded, clearly labeled data in the assistant's existing authored identity/instructions for the initial release, with edit and removal through its existing configuration page. Keep them in local agent configuration. Do not use the read-only Memory API as an undocumented write path, add an account, or create a competing personal-profile database. Explain before saving that a selected online model may receive the provided profile as part of the assistant's instructions. Do not request contact details, passwords or sensitive information. If global shared profile use is later needed, define it as a separate product decision.

## Curated local starter pack

Bundle reviewed, versioned skill directories in the release, along with source, license, dependency and content-digest metadata. An accepted starter-pack selection installs the exact local bytes through the existing safe-bundle and registry installation path. Preserve user-created or already installed names. No setup-time marketplace search, dependency download, script execution or external account creation. The user can unselect any item and manage skills later through the existing library.

| Capability | Candidate and adaptation | First useful result |
| --- | --- | --- |
| Meeting analysis | [Composio meeting-insights-analyzer](https://raw.githubusercontent.com/ComposioHQ/awesome-claude-skills/master/meeting-insights-analyzer/SKILL.md). Port the transcript and evidence workflow to the Botworks attachment/run authority, add decisions, action items and owners from the supplied notes; keep optional communication coaching grounded in the available transcript. Confirm upstream license and pin the reviewed version before redistribution. | Actionable meeting recap from pasted notes or a supplied transcript. |
| Product engineering | The available product-engineering guidance (frame-intent, explore-options, decompose-intent, plan-validation) and locally installed plan-composer/spec-builder. Package a small self-contained workflow for outcomes, problem framing, alternatives, requirements, implementation slices and verification. The existing plan-composer and spec-builder are ward-template-specific, so do not invoke them unconditionally. | A concise product brief and shippable plan. |
| Prototyping | Reuse Impeccable's relevant design principles and the available frontend-engineering guidance; [Anthropic frontend-design](https://raw.githubusercontent.com/anthropics/skills/main/skills/frontend-design/SKILL.md) is a second reference. Build a Botworks-compatible standalone HTML prototype skill that publishes artifacts through the existing agent capability without depending on Codex-specific CLI or subagent tools. | Clickable HTML prototype in the artifact viewer. |
| PowerPoint | The installed ppt-agent skill provides a presentation workflow but has separate runtime and isolated rendering requirements. Evaluate the [Anthropic pptx skill](https://github.com/anthropics/skills/blob/main/skills/pptx/SKILL.md) for editable slide generation and license compatibility. Ship a reviewed local PPTX skill with a minimal supported runtime and verify actual output; use the existing artifact viewer's Office preview. | Editable PPTX deck and preview. |
| Web search | Locally installed duckduckgo-search (inspect its actual DDG backend and dependencies; its current primary ddgs library can search multiple engines). Pin an explicitly DuckDuckGo-backed, bounded search workflow with source links, no profile/transcript data, and clearly scoped online requests approved by the user. | Source-linked answer to a research question. |

Show the six collection labels to novices, with 35 recommended skills and 42 available candidates. Keep internal skill names and provenance inside details. An installed skill is not necessarily runnable: the runtime readiness check must distinguish local required tools from optional capabilities, and a missing dependency has an explicit setup action later. Basic meeting, product and prototype instructions can work with text and existing file/artifact tools. PPTX and web search need actual local tool/dependency verification. Existing skills are reused when compatible; never replace an installed skill or silently enable a new egress path. Any required change to the constitution's egress exceptions must be ratified and made explicit before shipping web search.

The current agent schema has a discovery boolean, not a per-agent skill allowlist. The starter selection controls which packages are installed or suggested. Existing user skills remain discoverable according to existing policy. Do not introduce a second skill engine or claim fine-grained disabling that the runtime does not enforce.

## Expanded catalog and mockup

[Source-checked productivity catalog](../../ux/mockups/skills-catalog.md) contains 42 candidates across six collections. The 35 recommended candidates are preselected; the seven personal organization candidates are optional. Each collection supports individual selection and Select all. The interactive [setup prototype](../../ux/mockups/index.html) illustrates the four-screen journey; connection and skill installation are simulated.

## Architecture and ordered slices

| Slice | Deliverable | Acceptance |
| --- | --- | --- |
| 1 | First-run state and entry. Add a minimal daemon-owned versioned setup progress record via a contract-first preferences/setup extension. Derive readiness from existing provider and agent state; persist skip/resume/completion across desktop/browser. | Clean home opens setup; configured homes do not. Disconnect, reload and back/skip recover without a duplicate agent. |
| 2 | Provider step. Reuse the existing model connection and account authorization components; preset known services and hide advanced fields; filter to eligible chat models. | Local, online, existing and supported ChatGPT flows use current credential rules and handle missing models/auth failure. |
| 3 | Personal assistant step. Reuse the existing inspection/commit path and prompt compiler, unique identifiers, default Personal ward creation, deterministic instructions and profile review. | Human-readable name preserved; profile optional and locally editable; no workspace overwrite or duplicate on retry. |
| 4 | Starter pack review and install. Bundle licensed, pinned compatible files; expose readiness and preselect 35 skills across five collections. Reuse safe validation, registry and content-digest installation. Add no new skill engine. | Fresh offline install indexes the selected skills; existing installs retained; partial failure is resumable idempotently; no network or executable scripts during setup. |
| 5 | First task and workspace handoff. Launch the newly configured agent through the standard chat route; sample prompts populate the existing composer. | One normal sent message produces a useful answer; supported sample file task produces a real viewable artifact. Existing navigation and model controls remain available. |
| 6 | Verification and polish. Review novice journey, accessibility, 320px mobile and native WebKit; test error, retry, cancel, state resume, migrations and local/online disclosure. | First setup is understandable without documentation; every state has a clear next action; targeted tests, contract regeneration, reviewer and repository checks pass. |

Keep onboarding in a dedicated UI feature with a small coordinator in App.svelte. Extract reusable pieces only when actually shared. The daemon owns setup progress and write admission; the UI does not write state directly to disk. Only committed provider/agent/skill operations count as completed. Store no credentials or uncommitted profile draft in browser storage. A failed optional skill installation can be retried later and must not block a working assistant. Completion records the created assistant identity and happens once its agent/ward commit is confirmed.

## Delivery decision

The user confirmed the four optional personal fields and a curated local starter pack. The implementation should stay within the existing Botworks design system, with novice-focused copy and no new generic account or configuration subsystem. The approved clickable mock is retained as a visual reference. The shipped catalog is 42 original, source-informed Botworks instruction workflows embedded in the daemon. All packages are parsed and installed through the registry; local rendering and search dependencies are called out and are not provisioned by setup. The progress record under `~/.zbot/ui/onboarding.json` uses revision fencing and confirms the durable agent setup operation before completion.
