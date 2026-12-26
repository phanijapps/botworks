---
id: openspec.changes.archive.2026-12-14-adopt-eino-adk-for-agents.design
title: Adopt eino adk for agents — design
type: change
area: openspec
status: archived
summary: engines/einohand/goaldriver.go owns the current model/tool loop.
tags: [openspec, memory, wards, skills]
updated: 2026-12-19
---
# Design

## Context

`engines/einohand/goal_driver.go` owns the current model/tool loop. Root preparation resolves the agent definition, model, ward instructions, and memory. `delegation_child.go` prepares each child and starts another instance of the same loop. The skill inventory comes from the daemon’s session-scoped registry and feeds prompt metadata and the `karta skill` verbs. The daemon mounts a single engine, and the product’s conformance suite verifies that the model sees one tool schema. Ordinary Quick Chat uses the separate `daemon/chat` exchange path and is included in product parity checks.

## Goals / Non-Goals

Use ADK for execution while Karta owns authority, durable state, and the client lifecycle. Target a single engine deployment with the existing dependency, seams, and storage. Native model-facing skill and agent tools, automatic skill forks, and new checkpoint persistence are outside this release.

## Decisions

### Put the ADK loop behind the existing engine

Construct a `ChatModelAgent` and `Runner` for each root or child execution using the pinned Eino release. Adapt the existing model binding and `bash` dispatch at the engine boundary. Keep the current message types and build the runner input from Karta’s prepared prompt and durable history. This avoids an upgrade or stored-history conversion. A second engine or permanent fallback loop would double the execution paths Karta has to verify. [Pinned ChatModelAgent source](https://github.com/cloudwego/eino/blob/v0.9.23/adk/chatmodel.go), [pinned Runner source](https://github.com/cloudwego/eino/blob/v0.9.23/adk/runner.go).

Use the ADK model seam for provider fingerprint checks, steering, existing compaction and request limits, deadlines, and metering. Preserve each enforcement point’s meaning, including the difference between a tool round and a provider request. Keep tool policy and PreToolUse/PostToolUse inside the existing dispatch path so `karta` commands, including script bridge calls, are authorized and attributed by their inner capability name.

Use a single owner for the durable result and terminal state. Map ADK messages and tool calls to the existing records with stable IDs. Stream chunks without duplicating final output, and publish the terminal event after required writes, end hooks, and teardown. Karta’s stop endpoint drives the run context and existing child supervisor. Scope model errors, cancellations, deadlines, and persistence failures to their existing terminal outcomes.

Persist the assembled assistant tool-call row before enabling any resulting side effects. Preserve the existing order of calls within a model response, including where a later call depends on a prior ward transition. A scripted two-call turn with a failed assistant write is a cutover check.

### Load skill instructions through the scoped registry

Add `karta skill load <name>` as a mediated capability. Resolve the exact name using the existing current-session inventory. Reuse the registry’s collision precedence and person-only filtering. Keep list, search, and load consistent after ward transitions and check eligibility when the model requests the skill. Because the index contains a path and metadata, use a bounded read through the registry, apply its source-specific path rules, and validate the selected name and visibility against the same bytes used to return the Markdown body. A file replaced between selection and read must not leak content. Preserve supported personal symlink installs and keep package references usable under existing workspace policy. The operation accepts a skill name only and cannot read a caller-supplied path, execute a script, grant tools, fork an agent, or select a model.

Eino’s packaged skill middleware registers a model-facing tool. Karta can use progressive discovery and on-demand loading through its existing `bash` dispatcher, which already owns the consequences of loading skill content. This also keeps skill support compatible with existing frontmatter and hooks. [Pinned skill middleware source](https://github.com/cloudwego/eino/blob/v0.9.23/adk/middlewares/skill/skill.go).

### Keep the companion supervisor and move child execution onto ADK

Use the existing companion resolver, supervisor, and `run|wait|status|cancel|read` verbs. Each supervised child gets its own runner and task input, with the same resolved parent model binding, ward scope, and intersected capabilities. Preserve current child limits, overrides that narrow capabilities, no nested delegation, task result handling, and attribution to the parent call. Close and join children in the existing lifecycle before ending their parent.

A direct ADK AgentTool would expose another tool schema and couple companion lifetime to the tool invocation. The existing supervisor provides handles and lets the parent keep working while a companion runs. ADK runs the child’s model/tool loop behind that supervisor. [Pinned AgentTool source](https://github.com/cloudwego/eino/blob/v0.9.23/adk/agent_tool.go).

## Risks / Trade-offs

- **Loop semantics** — Probe streaming and non-streaming providers with a scripted model before switching. Verify multi-call ordering, partial streams, duplicate tool IDs, budget exits, steering, and cancellation during model and tool calls. Keep application limits authoritative and ensure any ADK iteration ceiling cannot silently preempt them.
- **Durable ordering** — Exercise errors before and after tool dispatch, child failure and timeout, stop races with completion, and reconnect. Verify the stored rows, emitted events, and terminal outcome agree.
- **Skill visibility** — Test a name collision, a person-only skill, disabled skills, a removed file, cross-ward loads, and the same cases in eligible companions. Discovery and tool traces must obey existing visibility and storage policies.

## Migration Plan

1. Compare ADK behavior against current root and child execution with scripted fixtures and document any adapter work needed for parity.
2. Migrate both paths in the same engine and add skill loading behind the existing dispatch. Keep repository architecture documentation aligned with the implementation.
3. Run the engine, daemon, and product conformance checks before removing the superseded loop from the release diff. Ship one engine with no runtime selector. Rollback uses the previous binary and its existing conversation schema. Verify it can read rows from the new path.
