# Karta Capability Backlog

> Phased roadmap from the current system toward a full personal-agent
> platform. Each item names the capability, the seams it builds on, and the
> rough change size (in OpenSpec changes). Items become OpenSpec changes when
> picked up; this document is the queue's source of truth. Sequencing below is
> recommended, not mandatory — but Phase 1 unlocks Phase 2's daily-driver
> value.

## Where we are (2026-11)

Done: providers plane (CRUD, keyring secrets, live model catalog) · bounded
goal runs behind the swappable `domain.AgentEngine` seam (with conformance
suite) · skills (registry, marketplace, byte-bound import) · MCPs (CRUD,
prober, paste-import) · hooks/wards · alaya memory + knowledge graph with
distillation and recall floors · Timeline Tree observability over the
contract API · engineering rules with mechanical enforcement.

## Phase 1 — Close the agent loop (next up)

### add-engine-delegation (subagents) — medium

Spawn sub-agents from a goal run: the engine's tool plane gains a delegation
tool that starts a child `RunGoal` with its own agent definition, streams
`domain.EventDelegation` (the event kind already exists), and folds the
child's result back into the parent run. Builds on: the agents registry
(already loads agent definitions), `contracttest` (a delegation scenario
joins the conformance suite), and the Timeline Tree (delegations must be
observable per constitution rule 4).

### add-cron-scheduler — small/medium

A scheduler package that triggers `RunGoal` on cron/timer expressions, with
scheduled runs visible as Timeline sessions and cancellable like any other
run. Turns Karta from "answers when asked" into "acts on its own calendar".
Builds on: the engine seam (nothing new), config tree (schedules live under
`~/.zbot/config/`), and the contract (a schedules CRUD endpoint, plus SSE
for upcoming runs — contract-first as always).

**Phase 1 exit:** a daily-driver local agent — you talk to it, it delegates,
it remembers, and it runs things on a schedule without being asked.

## Phase 2 — Reach the user where they are (the gateway)

### add-channel-telegram, add-channel-whatsapp — one each (large-ish)

Messaging-channel adapters over the daemon contract. This is the defining
capability of the personal-agent category: the agent lives in the apps the
user already uses, not in a dedicated window. Each channel is a pure adapter
implementing the existing `domain.Channel` seam — the channel-agnostic-core
rule means zero core changes. The real work per channel is auth/pairing,
allowlists/DM safety, mention activation in groups, and media passthrough.
Recommended first pair: Telegram (bot API is friendly), then WhatsApp.
Later fast-follows (Signal, Discord, Slack, email) reuse the adapter pattern
and should get cheaper each time.

### harden-mcp-tool-plane — medium

Goal runs already register MCP tools; this change makes them trustworthy
inside autonomous runs: per-tool timeouts, hooks/wards enforcement on every
MCP call, failure taxonomy in the Timeline, and rate limits. Strategic point:
browser automation, web search, and code execution all exist today as MCP
servers — hardening the MCP tool plane imports the whole tool ecosystem
without Karta writing tools. A native exec tool (with sandboxing) remains a
later option if MCP coverage disappoints.

**Phase 2 exit:** Karta answers in Telegram/WhatsApp, delegates, schedules,
and uses the wider MCP tool ecosystem safely.

## Phase 2.5 — Ward-based research (from docs/architecture/ward-research-exploration.md)

Sliced so each change is one session, independently valuable, and lands
on the last. Slice 1's proposal is live in openspec/changes/add-ward-vault.

### add-ward-vault — foundation (SLICE 1, IMPLEMENTED)

Vault root outside ~/.zbot (config `wards.vault_root`, default OS-aware
~/Documents/wards — the earlier ~/karta-wards idea was superseded during
design); internal/wards (schema parse, linter, archetype seeds
generic+research); GET /api/wards read-only; Wards sidebar surface
replacing the retired Code Wards placeholder. Constitution carries a
scoped ~/.zbot exception for the user-chosen vault.

### seed-operator-roster — support change (IMPLEMENTED)

Seeds the operator's portable content: five prompt-craft skills
(clean-code, explain-like-socrates, humanizer, book-reader, eagle-eye;
verbatim bodies, strict frontmatter) and a six-agent example roster
(research, reviewer upgraded; planner, writing, builder,
adversarial-reviewer added) tuned from `~/Documents/zbot`. Skills are
registry-visible but INERT until slice 2 injects recommendations; the
deferred ledger records what waits for the exec plane (slice 3:
ddg/pdf/browser/yfinance/ppt/skill-creator + general-purpose agent) and
wards (slice 3-4: spec-builder/plan-composer, ward clauses in agent
prompts).

### add-intent-analysis — SLICE 2 (after 1; FULL ARTIFACTS READY)

Pre-execution middleware for goal runs: deterministic router (trivial
bypass) + one small-model intent call writing the typed contract
(primary/hidden intents, solution path, complexity S/M/L/XL → step
budgets 4/8/16/24, index-validated skill/agent/MCP-tool
recommendations with drop-and-warn, ward_recommendation with exact-
match + reusable-domain naming, simple/graph approach gating). Semantic
resource index (alaya reserved kinds via the ONNX seam; listing
fallback). Task Analysis prompt section (fast-path instructions);
prompts seeded from the operator's ~/Documents/zbot/config/ set
(quality bar recorded in the exploration doc). Non-fatal degradation
everywhere; config kill-switch. OPERATOR REFINEMENTS (2026-11-24,
recorded in the change design): the composable system prompt folds in
as a new system-prompt capability (Role/Soul/OS/Tools/Custom + dynamic
Context/Task-Analysis/Skills sections; chat = static + memory only,
goals = full stack with memory AND knowledge recall); skills are
runtime-provisioned into ## Skills (no load_skill tool); the intent
prompt seeds per the adaptation table (Karta names, no 'coding' skill,
subdirectory/structure/graph fields dropped). Artifacts:
proposal/specs/design/tasks — validate green; apply after amending
tasks for the folded prompt-composition + provisioning work.

### add-ward-hosting — SLICE 3 (after 1; parallel with 2)

Ward tools for root agents (ward_use/ward_create with archetype);
sticky ward per run; **a ward runs as its own specialized mini-bot —
the ward's AGENTS.md/ward-agent prompt is the run's constitution**
(operator direction): ward_create instantiates the mini bot from an
archetype template, ward_use executes subsequent runs as that ward's
agent. Active Ward Template injection (layout + digest,
untrusted-data framing) into the run's agents INCLUDING children;
ward-scoped file tools (read/write/list within the active ward only —
Karta's first filesystem tool plane, bounded by the ward);
delegate tool contract grows the ward guard (children act via declared
roles; structural mutations return bounded requests to the root).
Biggest slice — split file tools first if it fights back.

### add-research-orchestration — SLICE 4 (after 3)

The spec→plan→tasks flow executed via SKILLS (operator decision):
seeded example skills (spec skill → spec.md, plan skill → plan.md,
task skill → tasks/*.md) whose outputs land in ward conf-declared
roles; an orchestrator agent definition (ward discipline, delegates to
specialists); end-to-end: intent → ward → skills run → tasks →
specialists implement → canonical page accumulates.

### add-alaya-ward-bridge — SLICE 5 (after 4, low priority; `goal-run-architecture.md` plans it under the capability's former name)

alaya indexes ward canonical pages as memory records (recall surfaces
ward knowledge in chat/goals); distillation optionally writes session
knowledge into the ward's pages. Both directions, own change.

## Phase 3 — Differentiators and depth

### add-mobile-client — medium

A mobile shell pairing with the daemon over the same contract (the API was
designed multi-client). Phone-side: camera, voice memo, notifications.

### add-media-plane — large

Images/audio/documents in and out through channels and the desktop shell;
transcription and TTS behind provider seams (local ONNX first where viable,
consistent with local-first).

### add-skill-synthesis (self-improving loop) — medium/large

The distiller already turns finished sessions into memory; this extends it
to propose skills from repeated successful patterns (draft SKILL.md into
staging, human-approves via the existing import flow). Keeps the
zero-hardcoded-agents rule intact: skills are proposed and adopted, never
silently self-installed.

### add-remote-presence — medium

Always-on deployment story (single-board/VPS), pairing-based remote access
to the home daemon, and supervision/restart — without moving state off the
user's device (local-first holds: remote clients, local truth).

## What we deliberately do NOT copy from the category

- **Cloud-hosted anything**: state stays local; channels are adapters, not
  data homes.
- **Silent self-modification**: skill synthesis proposes, the user approves.
- **Loop monoliths**: the engine stays swappable behind the conformance
  suite; the category's incumbents largely are their loops.

## Standing advantages to protect

Memory + knowledge graph in one local store with distillation; Timeline Tree
observability of every step; contract-first multi-client API; mechanically
enforced engineering rules. Every backlog item must strengthen, not erode,
these.

## Parked (operator direction, 2026-11-24)

Explicitly kept in the backlog — NOT next up:

- Phase 2 channels (Telegram / WhatsApp) and `harden-mcp-tool-plane`.
- The Wails desktop shell (the PWA covers the operator today).
- The recorded P2s across the archived ledgers: Leave on wardens,
  streaming error messages on /v1, per-ward model niceties, MCP http
  transports, shell sandboxing.

**Next slice:** intent-analysis enhancement — studied against
`~/projects/agentzero` (its intent agent + the operator's prompt set
in `~/Documents/zbot/config`), run as a SEPARATE agent that builds the
context packet and hands it to the Orchestrator agent. Known gaps:
(1) Settings has no intent-analysis agent LLM token configuration;
(2) intent analysis is not run as its own agent. Happy-path flow:
research session created → intent-analysis agent finds hidden intent
+ builds the context packet → Orchestrator agent (tools, skills,
subagents, knowledge, memory) achieves the goal → final response.
