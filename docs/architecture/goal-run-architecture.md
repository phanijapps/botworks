# Goal Run Architecture (Research Mode)

> *Renamed:* the Chitta capability became **Khosha**, then **Alaya**, on 2026-11-30 (rename-chitta-khosha, rename-khosha-alaya); this record keeps its original wording.

Status: the engine loop and delegation are in the code. Intent
analysis, skill provisioning, and ward hosting are planned in OpenSpec
changes `add-intent-analysis` (slice 2) and `add-ward-hosting`
(slice 3). The section "Current and planned parts" tells you which is
which. Dashed boxes in the diagrams show planned parts.

Written in ASD Simplified Technical English (ASD-STE-100).

## Technical names

This document uses these technical names: agent, archetype, chitta,
client, daemon, daemon database, delegate tool, delegation, eventbus,
goal, intent analysis, Karta, memory, knowledge graph, provider,
resource index, run, session, skill, SSE, step budget, sticky ward,
system prompt, Timeline, tool, ward, ward constitution, ward vault.

## Purpose

The goal run does autonomous work. The user gives one goal. The daemon
analyzes the intent, selects the resources, and runs a bounded loop of
steps until the goal is complete or the budget is used.

The goal run is the research mode of Karta. A ward can host the run.
The ward is a small specialized bot, for example "stock analysis" or
"india analysis". When a run enters a ward, the run uses the
constitution of that ward.

The goal run uses memory and knowledge. It recalls both chitta domains:
memory records and the knowledge graph.

## Parts

| Part | Job |
|---|---|
| Client | It sends the goal and shows the Timeline. |
| Daemon (`zbotd`) | It receives the goal and starts the run. |
| Intent middleware | It analyzes the goal before the run starts. |
| Intent agent | One small-model call. It writes a typed contract. |
| Resource index | chitta records of kind skill, MCP tool, and agent. |
| Ward vault | Wards outside `~/.zbot`. User data, read-only for the daemon. |
| Engine seam | `domain.AgentEngine`. The only engine interface. |
| eino adapter | The bounded loop. The only code that imports eino. |
| Agent roster | Agent files in `~/.zbot/agents`. The root delegates to them. |
| System prompt | The same composed sections as the chat, plus dynamic sections. |
| eventbus | It takes each event to the Timeline and to all clients. |

## Phase 1: intent analysis (before the run)

The intent analysis runs before the engine starts. It has these steps:

1. A deterministic router checks the goal. Trivial goals bypass the
   analysis. Examples: a greeting, or one quick fact.
2. For all other goals, the daemon makes one small-model call. The
   prompt comes from the file `~/.zbot/config/prompts/intent-
   analysis.md`. The user owns this file. The daemon seeds it from the
   operator version, with Karta names.
3. The runtime injects three lists into the prompt slots:
   `{{.Skills}}` from the resource index, `{{.Agents}}` from the
   resource index, `{{.Wards}}` from the ward vault index.
4. The intent agent returns one flat JSON object. It does not call
   tools. It does not browse. The runtime supplies the schema.
5. The daemon validates the contract against the index. A name that is
   not in the index is removed, and the removal is recorded as a
   warning event. The daemon never runs a hallucinated name.
6. If the JSON does not parse, the daemon retries once. If it fails
   again, the run continues without analysis. The event says
   `parse_failed`.

The contract holds:

- `primary_intent`, `hidden_intents`
- `solution_path` (it seeds the plan)
- `complexity`: S, M, L, or XL. The complexity sets the step budget:
  4, 8, 16, or 24 steps.
- `recommended_skills`, `recommended_agents`, `recommended_mcp_tools`
- `ward_recommendation`: `use_existing` with the exact ward name, or
  `create_new` with a reusable domain name and an archetype.
- `execution_strategy`: `simple` or `graph`, with an explanation.

The ward name must be a reusable domain category, never a task name.
GOOD: `financial-analysis`. BAD: `amd-q3-earnings`. The middleware
rejects a new ward when a listed ward already covers the domain.

## Phase 2: context assembly

The daemon composes the system prompt for the run:

```
# Role          (static, from config)
# Soul          (static)
# OS            (static, selected by operating system)
# Tools         (static)
# <Custom>*     (static, in order)
# --- dynamic sections below ---
# Context       memory records + knowledge graph, fused recall
# Task Analysis approach, ward pick, resources, step budget
# Skills        full bodies of the recommended skills
# Active Ward   the constitution of the ward (slice 3)
```

The `## Skills` section is the only way a skill enters the run. There
is no load_skill tool. The runtime provides the skills; the agent does
not fetch them.

The `## Context` section uses both chitta domains. The recall seam
fuses keyword, vector, and graph results. The simple run recalls
memory only. The goal run recalls memory and knowledge.

## Phase 3: the engine loop

1. The daemon calls `RunGoal` on the engine seam.
2. The eino adapter starts a bounded loop. The step budget from the
   intent contract bounds the loop. The default budget applies when no
   analysis ran.
3. In each step, the model sees the prompt, the history, and the tool
   list. It selects one action: a tool call, a delegation, or the
   final answer.
4. Each step, tool call, delegation, and error emits an event. The
   eventbus persists the event to the Timeline and streams it through
   SSE.
5. The loop stops when the model returns the final answer, or when the
   budget is used. A cancelled run stops at once.

### Delegation

The root agent delegates with the `delegate_agent` tool:

- The task must be complete and standalone. The child does not see the
  context of the parent.
- The agent must have a description. Agents without a description are
  not offered.
- `max_depth` in the agent file bounds the delegation depth. The
  seeded roster agents have depth 0: they delegate to nobody.
- The child runs with its own model override and its own tool list.
- The result of the child returns to the root as a delegation event.

Skills and agents stay different things. Skills enter the context as
provisions. Agents receive work through delegation. The system never
mixes them.

## Phase 4: ward hosting (planned, slice 3)

```
   intent contract: ward_recommendation
        |
        v
   +-----------------------------------------+
   |           root agent                    |
   |  ward_use("stock-analysis")             |
   |  ward_create("india-analysis",          |
   |              archetype="research")      |
   +-------------------+---------------------+
                       |
                       v
   +-----------------------------------------+
   |  THE WARD = a specialized mini bot      |
   |  ~/Documents/wards/stock-analysis/      |
   |  - AGENTS.md        the constitution    |
   |  - ward-conf.yaml   the layout law      |
   |  - stock-analysis.md  canonical page    |
   |  - log.md, pages/, sources/, data/...   |
   +-----------------------------------------+
```

The ward tools work like this:

- `ward_use(name)` makes the ward the host of the run. The run becomes
  sticky to that ward. All later steps of the session stay there.
- `ward_create(name, archetype)` makes a new ward from an archetype
  template. The templates live in the vault under `.templates/`. The
  daemon writes them once. The user owns them after the first write.
- When a run enters a ward, the daemon injects the `## Active Ward`
  section. This section holds the constitution of the ward (its
  `AGENTS.md`) and its layout template with a digest.
- The run then executes as the agent of that ward, under the
  constitution of that ward.
- The run gets ward-scoped file tools. These tools read and write
  inside the active ward only.
- Delegated children also receive the layout template. Children may
  read the ward and write through declared roles. A structural change
  to the ward goes back to the root as a bounded request.

The ward is user data. The daemon reads and lints the ward. The daemon
never changes user files, except the one-time template seeding.

## Diagram: the full pipeline

```
   CLIENT
     |  POST /api/goals
     v
 +---+--------------------------------------------+
 |                DAEMON (zbotd)                   |
 |                                                 |
 |  [1] INTENT ANALYSIS (pre-run)                  |
 |  +-------------------------------------------+  |
 |  | router ---- trivial? ---> bypass          |  |
 |  |   |                                       |  |
 |  |   v                                       |  |
 |  | intent agent (small model)                |  |
 |  |   prompt: intent-analysis.md              |  |
 |  |   slots: {{.Skills}} {{.Agents}}          |  |
 |  |           {{.Wards}}                      |  |
 |  |        |            |          |          |  |
 |  |        v            v          v          |  |
 |  |  resource index  resource   ward vault    |  |
 |  |  (chitta kind)   index      (Vault.Index) |  |
 |  |   skills/agents  mcp tools                |  |
 |  |   ----------------------------------     |  |
 |  |   typed contract: intents, path,          |  |
 |  |   complexity -> step budget, resources,   |  |
 |  |   ward pick (use_existing/create_new)     |  |
 |  +-------------------------------------------+  |
 |                     |  validation (drop + warn) |
 |                     v                           |
 |  [2] CONTEXT ASSEMBLY                           |
 |  +-------------------------------------------+  |
 |  | static: Role Soul OS Tools Custom         |  |
 |  | ## Context   chitta: memory + graph       |  |
 |  | ## Task Analysis                           |  |
 |  | ## Skills     provisioned bodies           |  |
 |  | ## Active Ward . . . . . . . (slice 3)    |  |
 |  +-------------------------------------------+  |
 |                     |                           |
 |                     v                           |
 |  [3] ENGINE LOOP (bounded, eino adapter)        |
 |  +-------------------------------------------+  |
 |  | model <- provider plane                   |  |
 |  | tools: builtin + chitta (+ MCP . . slice) |  |
 |  |                                           |  |
 |  |    +-> delegate_agent --> agent roster    |  |
 |  |    |        |            (max_depth,     |  |
 |  |    |        v             tool list)      |  |
 |  |    |    child run --> result event        |  |
 |  |    |                                       |  |
 |  |    +-> ward tools  . . . . (slice 3)      |  |
 |  |    |    ward_use / ward_create            |  |
 |  |    |        |                             |  |
 |  |    |        v                             |  |
 |  |    |    WARD VAULT (user data)            |  |
 |  |    |    ~/Documents/wards/<name>/         |  |
 |  |    |    constitution + layout + pages     |  |
 |  |    |                                       |  |
 |  |    +-> final answer                       |  |
 |  +-------------------------------------------+  |
 |                     |                           |
 |    every step --> eventbus --> Timeline --> SSE |
 |                                                 |
 |  storage: zbot.db (session, Timeline)           |
 |           chitta (memory + knowledge graph)     |
 |           ward vault (durable artifacts)        |
 +-------------------------------------------------+
```

Dashed items (`. . .`) are planned. Solid items are in the code or are
defined fully by change `add-intent-analysis`.

## Storage and memory

| Store | Holds | Who writes |
|---|---|---|
| `zbot.db` | Sessions, Timeline, compactions | The daemon |
| chitta | Memory records, knowledge graph, resource index | The daemon (distiller, registry watch) |
| Ward vault | Wards: constitution, layout, canonical pages, data | The user; agents through ward tools (slice 3) |
| Provider keyring | Credential values only | The daemon, in the platform keyring |

Slice 5 adds the bridge in both directions: ward pages become chitta
memory records, and distilled sessions can write into ward pages.

## What the goal run does not do

- It does not run without a budget. The step budget always bounds the
  loop.
- It does not execute a skill as code. A skill is context. Tools and
  agents do the work.
- It does not let a child change the structure of a ward. Only the
  root owns the workspace.
- It does not store state outside the device.

## Rules that apply

1. Only `internal/engine/eino/` imports eino. All other code uses the
   engine seam.
2. The intent analysis never calls tools and never browses.
3. Each recommended name is validated against the index before the run
   uses it. Invalid names are removed with a warning event.
4. Every step, delegation, tool call, and decision emits an event.
5. The ward vault stays outside `~/.zbot`. The daemon reads and lints
   it. The user owns it.

## Current and planned parts

| Part | Status |
|---|---|
| Engine seam, bounded loop, provider plane | In the code |
| Delegation (`delegate_agent`, depth grants, per-agent tools) | In the code |
| eventbus, Timeline, SSE streaming | In the code |
| Ward vault, linter, ward index, read-only API | In the code (slice 1) |
| Agent roster seeds (6 agents) and skill seeds (5 skills) | In the code |
| Intent middleware, typed contract, step budgets | Planned, `add-intent-analysis` |
| Composed system prompt, `## Skills` provisioning | Planned, `add-intent-analysis` |
| `## Context` recall of memory + knowledge in runs | Planned, `add-intent-analysis` |
| Ward tools, sticky ward, `## Active Ward`, ward file tools | Planned, `add-ward-hosting` |
| Ward pages to chitta bridge | Planned, `add-chitta-ward-bridge` |

## Related documents

- `simple-run-architecture.md` — the simple run (chat)
- `ward-research-exploration.md` — the ward concept and the slices
- `architecture-brief.md` — the founding record
- `../product/backlog.md` — the slice plan

### Compaction and citations

The operator selected exact preservation of user instructions and source
evidence. The daemon's compactor therefore refuses to summarize a historical
span containing nonempty authorized content, because citation patterns cannot
prove which material is evidence. It leaves the original context unchanged;
if the request no longer fits, the input guard asks for a larger model context
or a narrower task. This conservative rule reduces the ability to continue
long sessions. Previously compacted root histories are reconstructed from
retained root rows and currently approved tool projections rather than trusting
their old summaries. The durable transcript remains available to inspect.
Reclaim also skips a pending or previously selected delegation result, so it
cannot remove the receipt before the complete evidence is prepared. The
request budget then reports an actionable context limit if that evidence does
not fit.

The engine does not apply the legacy tool-result reduction cap or clear older
tool results when composing new runs, including when an embedded adapter sets
the legacy cap. Tool-specific access checks, approved projections and their own
security bounds remain in effect; exact preservation means the approved
model-facing view, not private or denied data. The independent 10,000-row
history safety bound reports its own limit and recommends a narrower session.
Incomplete historical tool batches stop the run with an explanation instead
of being silently removed. Historical session-feed reads without durable approval proof stop rather than
replaying private data. New post-hook-approved feed pages use a separate
history record: replay rechecks the reader's current access and each saved post,
and validates the page against the bounded snapshot digest. Feed pages never
become reader-owned excerpt sources.

### Original research purpose

A research session records the first admitted user goal and, when the first
analysis event is durably attributable, its original analysis. Follow-ups use
that purpose as bounded context without rerunning analysis or replaying its
old resource assignments. For legacy sessions without a durable first-goal
claim, the earliest surviving message cannot prove it was the original goal.
Karta therefore leaves the purpose unavailable instead of presenting or
injecting that message as the original. Legacy analysis also remains
ambiguous because old analyst executions do not carry an attempt link.
If every trace of an earlier run has been removed, an existing empty session
cannot be distinguished from a session that has never run.
Current permissions continue to govern all tool and model use.

### Slow work

`execution.slow_observation_ms` defaults to 60 seconds. A waiting model call
is not cancelled or replayed. When the threshold passes, the execution's
telemetry phase becomes `waiting` (an observation, not a failure) and returns
to `model` on the first real stream chunk; the execution records that a
progress instruction is queued. The instruction is added at that execution's
next request only if it fits, and otherwise remains queued. Provider failures
and explicit cancellation retain their actual outcomes.

### User steering lifecycle

An accepted instruction is recorded `queued` with its exact text. When it is
included in a request handed to the model, it is recorded `dispatched` (in
flight; no response yet); when a successful response or the first real stream
chunk is observed for that request, `confirmed`, which does not prove the model
followed it. An ambiguous provider failure, a cancelled run or an explicit
deadline after dispatch records `unknown`; an instruction still queued when the
run ends is `undelivered`. Every state is a durable, replayable event in both
engine loops; the legacy loop delivers steering at the same safe boundary as
its progress nudge (after a tool exchange, before the next request), and a
request refused before it reaches the model — too large, or not admitted —
ends the instruction `undelivered`, never `dispatched`. The independent
receipt anchors the terminal outcome; once one exists the in-flight record is
informational. Events
recorded before `confirmed` existed carry `dispatched` only after a response
was observed, so a `dispatched` record with no later outcome in an ended run
is a delivered instruction; clients do not offer it for re-sending.

### Model and agent time limits

Model, child and goal calls have no default time limit. Legacy daemon time-limit
settings remain readable but are not applied to new runs; a caller can explicitly
request limits in the run budget. Retrieval retains its separate per-attempt
limits. An explicit model-call timeout covers a request and safe pre-dispatch
fallback and does not replay a dispatched request or tools. The intent analyst likewise has no implicit deadline; an
explicit analyst setting remains effective. Historical timeout events remain
readable. Waiting for a provider is not proof of progress, and a
non-streaming request cannot be steered while in flight. Automatic slow-work
steering is described above; original-intent preservation remains planned
work.

### Recovery from saved work

A failed or partial goal may offer an explicit synthesis retry when its latest
attempt has approved saved tool projections. The daemon records attempt and
transcript boundaries and binds them to the resolved provider endpoint. A retry
sends a bounded packet from that attempt to one model call with no tools. It
does not replay searches, delegates, writes, or hidden child transcripts.
Results are labeled unverified and the retry is partial: a saved tool result
alone cannot prove that the goal's evidence requirements were met. Interrupted
attempts are closed at daemon startup so their approved evidence can be reused.
A later goal invalidates the older retry candidate.
Only projections that pass current reuse policy enter a retry; omitted material
is reported as incomplete. Model-authored plan criteria are also omitted from
the retry packet because they can quote material without source provenance.
Native fetch projections carry host-recorded retrieval time and reuse eligibility
in the same transaction as their approved view. Review and retry admit them only
within the 30-second source reuse window and only when response directives
permit reuse. Cache hits retain the original retrieval time. Older projections
without this metadata fail closed.
MCP and delegated results without reauthorizable provenance are excluded. A
retry answer and its terminal execution status are committed atomically.

For an active goal, the root may request an independent evidence assessment
after completing its plan steps and attaching approved sources. The host first
quiesces tool admission across the root and descendants. It accepts only a
bounded, complete set of current native-fetch projections and criteria quoted
verbatim from the current user goal. A distinct model on the root endpoint
assesses every criterion, full-goal coverage, and conflicts without tools.
The host checks current source policy, provider and catalog metadata at a short
admission barrier and binds an immutable endpoint and model before inference.
It checks them again at a short durable-decision barrier; the call consumes the
goal's model budget. Policy, locality and credential changes apply to future
admissions and do not revoke an already-admitted request, even if its network
send is still pending. A result is discarded if reauthorization fails.
Independent review requires host-issued native fetch receipts and rechecks
source-agent, hook, ward and freshness policy at model admission and again
inside the verdict's own transaction: a receipt withdrawn, a view rewritten or
the attempt ended between admission and commit refuses the verdict; two
reviewers racing to commit land exactly one; a source older than the reuse
window is never evidence. The instruction snapshot must be the original current
goal, and every accepted steering instruction must carry a proven chronology —
accepted with its receipt and resolved to confirmed, unknown or undelivered
with its receipt. A pending or unproven instruction declines the review before
any inference. Continuations are still declined until original-intent
preservation lands (the separate change). Steering is serialized with the stop
decision.
A sufficient assessment closes further tool admission and asks for synthesis;
it does not verify facts — the result is reported as unverified — and the
resulting goal remains partial. Conflicting, incomplete (an uncovered goal or
an unsupported criterion) and unavailable-source (a citation outside the
admitted packet) verdicts are recorded as insufficient and leave exploration
running. Missing or
unapproved evidence, unsupported source types, a missing reviewer, insufficient
budget, policy changes, explicitly requested deadlines, or a negative verdict reopen exploration. The reviewer and shared completion transport impose no default wall-clock deadline; cancellation and explicitly requested model limits still apply. A slow review emits a replayable waiting event without claiming to steer the in-flight call. Synthesis-only recovery is also unbounded by default and remains explicitly cancellable; it emits an elapsed-time waiting event at the configured observation threshold.

The optional `providers[].prefer_tier` setting controls catalog ordering and
host validation of unpinned intent suggestions (`cloud` by default, or
`local`). When a tool-capable cloud model is catalogued, cloud preference
rejects a local suggestion unless the root or ward is local. Pins and locality
policy still take precedence; catalog membership does not prove reachability.
An explicitly selected run model takes precedence over the ward's execution
pin; when no run model is selected, the ward pin applies. The analyst retains
its own model-selection precedence and is a separate, policy-aware model call:
the run model's locality routes the run and never gates analysis, so an
explicit local or unknown-locality model still gets intent analysis from the
configured analyst (the explicit run selection itself is never raised to a
cloud model). Only a local-only session, where nothing may leave the device,
bypasses analysis.
Provider Settings can declare an endpoint's default `local` or `cloud`
locality when discovery leaves it unknown. Known, endpoint-bound model
metadata wins over that default. Managed provider files persist an endpoint
fingerprint with the declaration, and an endpoint edit invalidates it until
the operator declares locality again. For a read-only `config.yaml` provider,
`locality_endpoint` must equal the SHA-256 hex digest of the provider type,
a NUL byte, and the exact base URL; an absent or stale digest leaves locality
unknown. The selected endpoint and effective tier are checked again after
analysis and before the root model runs. The daemon re-admits every restricted
root and child call against the current provider, credentials and catalog tier,
and rechecks the binding before accepting a result. An initially unknown root
may use only its original model and endpoint while it remains unknown or local.
Embedded adapters fail closed when their host has not installed the admission callback.
An unpinned, intent-assigned cloud child can fall back to a catalogued,
tool-capable local model when its first model request fails at the dial stage
before any connection or request write. Each local call revalidates and admits
an immutable endpoint and locality, checks its input budget, and records the actual
model. Pins, ambiguous failures, and later failures after work has started do
not trigger this fallback. Descendant model calls stay known-local and are
revalidated at each admission; cloud-pinned descendants are refused. Model-based
cloud compaction is disabled for the fallback subtree. The subtree can still
return approved handoffs to its already-cloud parent; this is not a local-only
session or a restriction on separately permitted shared-memory tools.

Delegated handoffs may include IDs for posts the child has already promoted to
the shared feed. The bounded envelope carries no feed body: the parent reads
shared posts using the session feed's authorization and tool hooks. A plan's
work-completion status does not verify its acceptance criteria; until evidence
assessment establishes their satisfaction, a final result remains partial.
The full child write-up is stored locally, but `karta_read_delegation` currently
returns a fixed unavailable error before reading it. Source and recipient
provenance must be reauthorized before those details can safely reach hooks or
another model. For finalized root rounds where no delegation result hook ran,
the parent model receives the complete write-up and approved source views after
budget and source-policy checks. Selection is recorded for reauthorization on
continuation. Audited nested write-ups and approved source views are included
when their entire proof chain is available. Matching hooks and unsupported
source provenance still require work before full delivery can be guaranteed.
Fixed builtin refusals are recorded with their tool occurrence and checked
under the source-admission lease. They can satisfy handoff audit pairing in
the same run or a continuation. Child refusals retain their guarded ancestry;
their fixed denial messages do not count as source evidence for hook review.
Native-fetch denials can also satisfy pairing when their fixed refusal receipt
and original root or guarded child occurrence revalidate.

For a separate live smoke check, start a small research goal in a new session
with an installed research agent and a working search capability. Ask for one
short fact with one public primary source, confirm the source call and model
attribution in the Timeline, and inspect the answer and any reported gaps.
If the run fails after saving approved work, use Retry synthesis and confirm
that no new search or delegation occurs. This optional manual check uses real
providers and network access; automated tests use fake providers only.

Synthesis reuse is currently limited to the built-in bounded HTTP fetch. Saved
MCP and delegation projections lack the capability identity needed to detect
replacement, so retry fails closed for them. A current tool hook matching a
saved fetch also blocks reuse because the old call's complete input is not
available to rerun the hook. The registry generation stays fixed through the
bounded model call; registry edits may wait for that call to finish.

Synthesis recovery reconstructs the original goal and retained user messages
through the failed attempt, including steering, together with approved evidence
in a bounded database snapshot. A text-match flag avoids repeating the original
purpose without claiming which historical message first owned it. If no
original purpose was recorded, recovery labels it unknown instead of inferring
it from the first surviving message. It preserves those strings exactly and stops
when the safe reconstruction bound or model input budget is exceeded, or
a reauthorized source cannot be represented without changing its bytes. Sources
that cannot be reauthorized remain excluded and the answer remains partial.
