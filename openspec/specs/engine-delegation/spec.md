# engine-delegation Specification

## Purpose

Sub-agent delegation inside goal runs: Claude-style frontmatter definitions,
per-agent tool inventory, bounded depth grants, observable child runs, and
results folded back as tool outcomes.

## Requirements

### Requirement: Agents are defined in frontmatter markdown

Agent definitions SHALL be single markdown files under the config tree's
agents directory: YAML frontmatter (name, description, optional qualified
model, optional tools allowlist, optional max_depth) with the body as the
system prompt. Decoding SHALL be strict (unknown fields are load errors).
An agent without a description SHALL load but SHALL NOT be offered for
delegation. Existing YAML specs SHALL keep loading unchanged.

#### Scenario: Frontmatter agent loads
- **WHEN** the registry loads an agents directory containing a markdown file with valid frontmatter and a body
- **THEN** the snapshot carries the agent with its system prompt, model override, tool allowlist, and max_depth

#### Scenario: Unknown frontmatter field is a load error
- **WHEN** an agent file carries a field the spec does not define
- **THEN** the load reports a typed error naming the file and field, and the snapshot excludes it

### Requirement: Agent-named runs use the agent's wiring

A goal run whose request names a configured agent SHALL resolve that agent
and run with its system prompt, its model override when present, and its
tool allowlist; an unknown name SHALL fail typed before any model call; an
empty name keeps the default wiring. This closes the agent half of the
pinned unwired-fields finding.

#### Scenario: Named agent run
- **WHEN** a goal run names a configured agent with a model override
- **THEN** the run uses the agent's system prompt and qualified model, and the Timeline records the agent on its events

#### Scenario: Unknown agent fails typed
- **WHEN** a goal run names an agent that is not configured
- **THEN** the run fails with a typed error listing configured agents, before any provider call

### Requirement: Delegation is a depth-granted tool
A run SHALL be offered a delegation tool only when its depth grant allows
further delegation (agent max_depth, bounded by the config hard cap
`delegation.max_depth`, default 1 — the hold on nesting). On the ADK path
each delegatable registry agent SHALL be offered as a task tool (the child
runs as its own `ChatModelAgent` with isolated context; the child's final
answer is the tool result) — or, if the operator keeps the dispatch surface,
one `delegate_agent` tool whose description lists delegatable agents with
their descriptions. Invoking a delegation tool for an unknown or
non-delegatable agent SHALL return a typed tool error the model can see. A
successful delegation SHALL start a child run under the named agent
(depth+1, the child's own inventory, no delegation tool unless its grant
allows), SHALL emit the child's lifecycle as delegation events into the
parent's stream (child steps attributed to the child's execution), and
SHALL return the child's final answer as the tool result. Cancelling the
parent SHALL cancel children.

#### Scenario: Delegate and fold back
- **WHEN** a granted run delegates a task to a configured agent that completes
- **THEN** delegation events for the child's steps appear in the parent's stream and the tool result carries the child's final answer
#### Scenario: Depth refusal is invisible by construction
- **WHEN** a run's depth grant is exhausted
- **THEN** the delegate tool is absent from its offered tools (the model cannot attempt it)
#### Scenario: Unknown delegation target
- **WHEN** the model invokes a delegation tool with an unconfigured name
- **THEN** the tool returns a typed error listing configured agents, and the parent run continues
#### Scenario: Cancellation propagates
- **WHEN** a parent run is cancelled while a child is mid-flight
- **THEN** the child's run ends cancelled and the parent's stream closes without hanging
#### Scenario: The depth cap holds nesting off regardless of grants
- **WHEN** an agent's `max_depth` is raised above 0 while `delegation.max_depth` is 1
- **THEN** a delegated child is still not offered the delegate tool; raising the cap to 2 is what allows nesting

### Requirement: System-role agents are never offered for delegation

Agents reserved for host-run steps (the intent analyst) SHALL be excluded
from the delegate tool's routing table regardless of their description,
and an invocation naming one SHALL return a typed not-delegatable tool
error. They remain in the roster for Settings and for goal requests.

#### Scenario: The analyst is absent from the routing table
- **WHEN** a granted run's delegate tool is described while `intent-analyst` is configured with a description
- **THEN** the routing table omits it

#### Scenario: Invoking the analyst fails typed
- **WHEN** the model invokes `delegate_agent` for `intent-analyst`
- **THEN** the tool returns the not-delegatable error and no child run starts

### Requirement: Child work is attributed on the wire

Every step a delegated child takes SHALL reach clients with the child's agent name and execution id, on the durable row and the live frame alike, and the transcript rows a child writes SHALL carry the same attribution — so a surface can show who did what without inferring it from order.

#### Scenario: The transcript names the author

- **WHEN** a delegated child writes its final report
- **THEN** that assistant row carries the child's agent name and execution id, distinct from the root's rows

#### Scenario: The stream names the author

- **WHEN** a child's tool call is streamed live and later replayed
- **THEN** both frames carry the child's agent name and execution id

### Requirement: Delegated runs share the root's tool plane

A delegated child SHALL inherit its immediate parent's permitted tool plane, including available builtins, memory, ward file/shell, and live MCP tools. Runtime availability and host policy still apply. An omitted allowlist SHALL inherit, an explicit empty one SHALL offer no tools, and a nonempty list SHALL only narrow access. Existing role and depth restrictions still apply.

#### Scenario: A research child can search
- **WHEN** the root has MCP search tools mounted and delegates a research task
- **THEN** the child is offered those tools and its web searches appear as its own attributed tool calls

#### Scenario: A nested child cannot regain excluded tools
- **WHEN** a parent cannot use a mounted shell, CLI, or programmatic tool mechanism and its child requests it in its allowlist
- **THEN** the mechanism is not offered and cannot be used through delegation

### Requirement: A tool-free first answer is nudged once

When an agent declares `require_tool_use: true`, a run under that agent whose FIRST completion carries no tool calls SHALL receive exactly one bounded nudge — the answer is returned to the model with the instruction to use the tools the task requires and report only what it actually did, or state explicitly that it could not — before the next answer is accepted as final. The nudge SHALL be observable as an agent-step event. Runs without the declaration are unaffected.

#### Scenario: The narrated research report is caught
- **WHEN** a research agent with `require_tool_use: true` answers its delegated task with prose describing tool calls it never made
- **THEN** the engine nudges it once before accepting an answer, and the Timeline carries the nudge event

#### Scenario: A synthesis task is not penalized
- **WHEN** an agent without `require_tool_use` answers directly
- **THEN** the answer is accepted on the first step exactly as before

### Requirement: The fold-back carries deliverable receipts

For hosted ward runs, Karta SHALL include structured existence receipts for delegated output paths (relative paths or bare filenames with alphabetic extensions, not URLs) without treating existence as proof of creation. It SHALL mark paths escaping the ward, including through symlinks, as not verified. It SHALL NOT append ward file receipts without a ward.

#### Scenario: Missing deliverables are visible to the root
- **WHEN** a child claims files it never wrote and they are absent from the ward
- **THEN** the handoff lists each named path as not on disk, and the root can assess the report without spending steps on verification

#### Scenario: A bounded result has both present and missing receipts
- **WHEN** the child's answer needs a preview and the named path receipts fit in the handoff
- **THEN** every receipt stays alongside the summary and outcome on live handoff and replay

#### Scenario: The named file receipts do not all fit
- **WHEN** host file receipts exceed the handoff budget
- **THEN** the handoff flags omitted detail and gives the owning execution an approved reference to the full local result and host checks

#### Scenario: A pre-existing file is not proof of a write
- **WHEN** a named output path exists but the runtime observed no write attributable to the child
- **THEN** the receipt records existence, not creation

#### Scenario: Karta observes a ward tool write
- **WHEN** the child writes a file using the ward write tool and it is still present at handoff
- **THEN** the receipt distinguishes that observed write from bare existence

### Requirement: Child runs execute on the ADK spine
Delegated children SHALL run as ADK agents with the same middleware spine
as roots (tool plane, persistence, budget, context budgeting), their events
surfacing in the parent's stream through the child-event bridge with
child attribution, and their rows persisting under the child's execution
record exactly once.

#### Scenario: A child's steps are attributed once
- **WHEN** a delegated child performs model and tool steps
- **THEN** its rows persist under the child's execution, its steps surface in the parent's stream attributed to the child, and nothing is double-persisted

### Requirement: SubagentStop is advisory on the fold-back
When a delegated child returns, the delegation SHALL raise SubagentStop
with the child's agent, status and execution in the payload before the
answer folds back. A block or warn SHALL append the hook's reason to the
fold-back so the root reads it next to the child's answer; an allow SHALL
leave the fold-back unchanged.

#### Scenario: The root reads the hook's reason beside the report
- **WHEN** a SubagentStop hook warns about a child's report
- **THEN** the fold-back carries the warning after the child's answer and the decision is on the Timeline attributed to the child

### Requirement: Full delegation results are available by scoped range
For newly recorded oversized delegation results visible to the model, the engine SHALL provide an occurrence-specific reference for bounded reads within the owning execution and session. The reference SHALL work after restart while the result remains available and SHALL NOT expose results blocked by PostToolUse, unauthorized historical rows, or unrelated records.

#### Scenario: Results with the same tool call ID remain distinct
- **WHEN** two oversized results in one execution reuse a provider tool call ID
- **THEN** each of their references reads only its own durable occurrence in bounded chunks

#### Scenario: An unrelated or blocked result is requested
- **WHEN** a model tries a reference for another execution, a blocked result, or a historical result whose authorization cannot be established
- **THEN** the engine denies the read without exposing the original content

#### Scenario: A range reply is blocked by a hook
- **WHEN** PostToolUse blocks a specific range reply from an otherwise readable delegation result
- **THEN** the reply's raw bytes remain in the audit record but are hidden from live and resumed model context, and the reply cannot be referenced for another raw read

### Requirement: Slow children receive goal-preserving steering
Elapsed time alone SHALL NOT terminate a child model call. Steering SHALL be delivered only at a safe boundary with the original goal and current constraints, and Karta SHALL distinguish queued, dispatched and confirmed states.

#### Scenario: Long-running child
- **WHEN** a child exceeds its observation threshold without a provider error
- **THEN** Karta reports waiting and queues a concise finish-efficiently instruction without cancelling, switching models or repeating work

#### Scenario: Explicit cancellation
- **WHEN** the user cancels the run
- **THEN** active children receive cancellation and completed research remains available

### Requirement: Delegation outcomes require a usable result

Karta SHALL NOT report a successful task outcome for a blank visible response without a verified requested deliverable. It SHALL preserve a faithful lifecycle status and any observed finish reason. Configured evidence capabilities SHALL be checked before dispatch and require a matching successful operation for a successful task outcome.

#### Scenario: Reasoning fills the delegated output budget
- **WHEN** the model returns reasoning but no visible answer and Karta has verified no requested deliverable
- **THEN** the handoff is a non-success and preserves the observed reason when available

#### Scenario: A configured search requirement is unmet
- **WHEN** a delegate is required to search but has no allowed search capability
- **THEN** the handoff is blocked before model inference
- **AND** an unrelated successful tool call cannot satisfy that requirement when search is available but unused

### Requirement: Oversized read requests remain bounded and useful

Karta SHALL cap a positive delegation read length to the configured safe maximum rather than reject it solely for being too large. The same scoped reference authorization, offset validation, encoding and post-hook policy SHALL apply. The response SHALL report the actual next offset.

#### Scenario: The parent requests 14000 bytes from a saved response
- **WHEN** the reference is allowed and its offset is valid
- **THEN** the read returns no more than 4096 bytes and a continuation offset without revealing any denied response
