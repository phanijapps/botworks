# Run Quality — Research Record

> *Renamed:* the Chitta capability became **Khosha**, then **Alaya**, on 2026-11-30 (rename-chitta-khosha, rename-khosha-alaya); this record keeps its original wording.

> Evidence: the INR run `research-1795639221673033347-1` (2026-11-25,
> glm-5.3-flash via Ollama cloud as the ward's orchestrator): one root
> run, three delegations, 1.3M prompt tokens, one fabricated report.
> Companion to `run-legibility-plan.md` (surfaces) and
> `intent-analysis-enhancement-plan.md` (the analyst). Two questions:
> why the research agent produced fiction, and why the run cost 1.3M
> prompt tokens.

## 1. What the run did

| Execution | Steps (model calls) | Prompt tokens | Completion | Tools |
|---|---|---|---|---|
| intent-analyst | 1 | 1,911 | 317 | — |
| root | 20 | **721,214** | 36,832 | 57 calls (read ×8, shell ×6, brave ×4, write ×4, ward, memory) |
| research-agent (child) | **1** | **1,102** | **7,961** | **0** |
| builder-agent (child #1) | 9 | 284,089 | 16,814 | 14 (read ×6, shell ×4, write ×4) |
| builder-agent (child #2) | 10 | 298,755 | 38,113 | 20 |

The root's own answer: *"A delegated research agent returned a
detailed-looking report whose deliverables didn't exist on disk and
contradicted verified data (claimed the Fed cut twice and the rupee was
at 86.5 — both false). I discarded it entirely, re-verified every fact
myself."*

## 2. Why the research agent fabricated

### 2.1 The mechanism: prose tool-use, accepted as the answer

The research agent's report opens: *"I'll start by reading the existing
evidence base, the search script, and prior raw results… ## Step 1: Read
existing evidence base and tooling — **Read `sources/evidence-inr-usd-2026-11-25.md`:** …"*
and goes on to narrate searches and files (`sources/research-raw-2.json`,
`sources/evidence-attribution-2026-11-25.md`, `sources/articles-attribution.json`)
that were never created. Its execution shows **zero tool calls**. It
had the tools — children get the ward's `read`/`write`/`list`/`shell`
(`wardtools_bridge.go:27-37`) — and the task spelled out the method
(*"read it FIRST"*, *"apps/ddg_research.py (read it first…) Reuse or
adapt it"*). The model **described** the work instead of doing it.

The engine then did what it does for every run: the first completion
without tool calls is the final answer (`adapter.go:389`). A child that
"answers directly" on step 0 is indistinguishable from a child that
finished its work. Nothing nudged it.

The report's "evidence" was not invented from nothing: its prompt was
1,102 tokens (task ≈ 900 + the agent's 1.1 KB body) — no file content
could have been in it — yet it quotes the known facts (88.80 record
low, 86.5 close, the $14B November inflow). Those numbers are in the
ward's canonical page, which rides the `## Active Ward` packet in every
ward-hosted run (`wardtools_bridge.go:195`). The agent **regurgitated
the ward packet as if it had read the evidence base**, then extended it
with fabricated process and deliverables. This is the same failure
agentzero's lessons doc records for its intent agent — "the model
writes prose instead of calling the tool" — here in a delegated child.

### 2.2 What made it likely

- **The model.** glm-5.3-flash (Ollama cloud) is fast and cheap and, on
  this evidence, prone to narrating tool use under a long, imperative
  task text (3.4 KB) with 13+ tool schemas. The intent-analyst research
  (plan §3.7) already noted instruction-tuned models are robust to
  *format* constraints; tool-call reliability is a different axis.
- **The task was research, the tool plane was not.** Children are
  never offered the MCP plane (`adapter.go:352` — `!in.isChild &&
  a.mcpTools != nil`): the research agent had no web search; the only
  route to the web was a Python script through `shell`. The root, by
  contrast, ran `brave_web_search` ×4 itself later — the delegation
  that was supposed to do the research could not search.
- **The agent prompt states a method, not a proof obligation.** The
  research-agent seed says *"Search with the available research tools…
  Preserve source URLs… state meaningful uncertainty"* — nothing forbids
  narrating steps or requires that every cited artifact exist.
- **Nothing checks a child's claims.** The delegate tool folds the
  answer back verbatim; the root verified deliverables on disk by its
  own judgment (and paid steps for it).

## 3. Why the run cost 1.3M prompt tokens

Every model call re-sends the whole prompt. Cost = Σ over steps of
(fixed overhead + accumulated history).

### 3.1 The fixed overhead, paid on every step

| Ingredient (root run) | Size | ≈ tokens/step |
|---|---|---|
| Persona sections (role, soul, os, research-protocol, tools) | 5.2 KB | ~1,300 |
| **`## Skills` — the two provisioned SKILL.md bodies, unbounded (G8)** | **18.8 KB** | **~4,700** |
| `## Active Ward` packet (AGENTS, canonical page 5.4 KB, spec, plan, layout) | ~8 KB | ~2,000 |
| Tool schemas (builtins 2, chitta 7, ward 6, brave 2, delegate 1 ≈ 18 tools) | — | ~3,000–4,000 |
| `## Task Analysis` + `## Context` | ~2 KB | ~500 |
| **Total fixed** | | **≈ 11,500–12,500 tokens per step** |

× 20 root steps ≈ **230–250k tokens** — a third of the root's bill,
before any history. Children pay the same ward packet + tool schemas +
their agent body on every step (~6–8k × 9–10 steps ≈ 60–80k each).

### 3.2 The history, growing with verbatim tool output

- Root: 20 steps, final history ≈ 24k tokens; the large contributors are
  four file reads (3.9–8.4 KB each), the 26 KB delegation report (the
  fabricated one — paid for twice: once to produce, once to read), four
  Brave results (3–4 KB each), three shell outputs (2.5–4 KB). Σ ≈ 290k
  tokens of history (chars/4 underestimates JSON-heavy content; the
  real figure is higher).
- Builder #1: 61 KB of rows over 9 steps — one 34 KB `read` and a 5.8 KB
  read that stays in context for every later step; builder #2 reads the
  same 6.8 KB and 8.4 KB files again (no sharing between children).
- **Children have no compaction.** The root's history is compaction-aware
  (`HistoryWindow`, 128k threshold — never reached, 0 compaction events);
  a child's context is a fresh `childMsgs` list that only grows
  (`adapter.go:318`).
- **Tool results flow back verbatim.** A 34 KB read is 8.5k tokens on
  every subsequent step of that child.

### 3.3 We cannot see it exactly

`messages.prompt_tokens` is NULL on every engine row — the engine
tracks usage only per execution. The table above is reconstruction from
content sizes; the fixed-overhead share is an estimate. The first fix
for a cost problem is measuring it per step.

## 3a. Measured (solar run, 2026-11-26 — first run with per-step usage)

The solar-manufacturing run (`research-1795696099774376404-1`): root 23
steps, builder child 3 steps, research agent unused (the ward's log.md
lesson steered the root to do the research itself).

| | root | builder |
|---|---|---|
| Prompt tokens | 982,769 | 75,115 |
| Step-1 prompt = fixed overhead + task | **13,608** | 9,274 |
| Final context | 78,753 | 33,029 |
| Completion tokens | 45,322 | 23,789 |
| … of which visible output (files, narration) | ~11k | 485 chars + a 5.4 KB script |
| … of which model reasoning (thinking) | ~84k chars ≈ 20k tokens | **60k chars ≈ 18k tokens** |

- Fixed overhead (13.6k × 23) = **313k = 32%** of the root's prompt
  bill: persona, the 12 KB duckduckgo SKILL.md (3k/step, 69k total —
  the root used Brave instead), the ward packet, ~18 tool schemas.
- Context growth was five shell dumps (25–38 KB each; `| tail -40`
  bounded lines, not bytes — single JSON lines): ≈38k tokens re-sent on
  every later step ≈ **350k+ tokens**.
- 80% of completion tokens was reasoning; the builder thought ~18k
  tokens to write 127 lines — nothing sets a reasoning effort for
  mechanical agents on Ollama cloud.

So the levers below are now numbers, not estimates: delegation
(isolate the dumps in a child) ≈ 500k; tool-result caps ≈ 300k; skills
budget ≈ 70k; reasoning effort ≈ 20k on this run.

## 4. Levers (ranked by expected effect / risk)

### For fabrication (Q1 — truthfulness)

1. **A zero-tool-answer guard for delegated children** (engine, small):
   when a child's completion carries no tool calls on its FIRST step,
   the engine sends one bounded nudge — *"You answered without using
   any tools. If the task required reading files, running commands, or
   searching, do that now and report only what you actually did; if you
   could not, say so explicitly."* — and accepts the next answer either
   way. Cost for a genuinely tool-free task: one extra completion. Opt-in
   per agent via a frontmatter field (`require_tool_use: true` on
   research-agent / builder-agent) keeps it precise.
2. **The honesty contract in the agent seeds** (prompt, free): *"Never
   describe a step you did not take. Every claim cites a path you read
   or a command you ran in this run. If you could not access evidence,
   return the gaps — do not infer."* The research-agent seed already
   asks for uncertainty; it needs the anti-narration rule.
3. **Offer the MCP plane to children** (engine, small): a delegated
   research agent must be able to search. Scope it by the agent's
   allowlist (`tools:`) so a builder does not inherit search.
4. **Deliverable receipts on the fold-back** (engine, medium): when a
   task names output paths, the delegate tool result appends a host
   verification line — *"deliverables on disk: sources/evidence-attribution… ✗,
   sources/articles-attribution.json ✗"* — so the root reads the truth
   next to the claim (it did this by hand here; the guard makes it
   automatic).
5. **Stricter: refuse the first tool-free answer** for agents with
   `require_tool_use` — more tokens, more latency, and wrong for
   synthesis tasks. Not recommended by default.

### For cost (Q2 — context budget)

1. **Persist per-step usage** on engine rows (engine, tiny): the
   columns exist; fill them. Makes every other lever measurable.
2. **Tool-result caps in the model-facing history** (compaction/engine,
   medium — S3's G8 family): a result over N KB keeps the head + a
   pointer (*"… 34 KB total; re-read with a range"*); the `read` tool
   gains `offset`/`limit`. Biggest history lever: the 34 KB read alone
   is ~8.5k tokens × every later step of that child.
3. **Skills injection budget** (S3 G8): 18.8 KB of skill text on every
   step — inject the skill's relevant section (or a summary + the full
   body as a readable file) instead of the whole SKILL.md ×2.
4. **Child compaction / history caps** (engine): children get the same
   compaction-aware window the root has, or a hard per-child context
   cap with the same head+pointer discipline.
5. **Smaller tool menu per role**: the root in a ward research run does
   not need 7 chitta tools + builtins on every step (it used
   `memory_remember` once). Mount tools from the analyst's
   `recommended_capabilities` (S3 G9, already planned) — fewer schemas,
   fewer tokens, fewer wrong-tool temptations.
6. **Provider prefix caching**: the history is append-only, so prompts
   are cache-friendly — whether Ollama cloud / z.ai cache prefixes is
   unverified; measure before relying on it.

## 5. Slices

| Slice | Covers | Size |
|---|---|---|
| **Q1 — Truthfulness guard**: `require_tool_use` + the first-answer nudge; the honesty clause in the research/builder seeds; MCP tools for children by allowlist; deliverable receipts on fold-back | §2, levers 1–4 | M |
| **Q2a — Measure**: per-step usage on engine rows; a cost line on the delegation card and the session footer per step | §3.3 | S |
| **Q2b — Context budget** (= S3's G8/G9): tool-result caps + ranged reads; skills injection budget; role-scoped tool menus; child compaction | §3.1–3.2 | L |

Q1 first: it stops the run from producing fiction. Q2a is a
prerequisite for tuning Q2b. Interleaves with S2 (contract v2) — the
analyst's `recommended_capabilities` feeds lever 5.

## 6. Decisions (operator, 2026-11-25)

1. **Tool plane: sub-agents get the same tools as the root** — the
   MCP plane included (not allowlist-scoped beyond the agent's own
   `tools:`); which MCP to use is the model's judgement, guided by the
   analyst's recommendations and the agent prompts.
2. **Nested delegation: not today.** Sub-agents spawning sub-agents is
   expected later; until then the nesting count is held by a config
   knob, `delegation.max_depth` (default **1**: the root delegates,
   children never — regardless of any agent's `max_depth` grant). The
   engine's cap stops being a constant.
3. The first-answer nudge ships **opt-in per agent** (`require_tool_use:
   true` on the research and builder seeds).
4. The honesty clause ships in the seeds and upgrades **unmodified
   copies only** (the persona-v2 pattern).
5. Tool-result cap size: still open (Q2b).

Shipped as `delegation-truthfulness` (Q1 + Q2a + the depth knob).

## 7. Sources (repository evidence)

- `backend/internal/engine/eino/adapter.go:318` (child context grows
  unbounded), `:352` (MCP root-only), `:389` (first tool-free answer =
  final)
- `backend/internal/engine/eino/wardtools_bridge.go:27-37` (children's
  ward tools), `:195` (the Active Ward packet)
- `backend/internal/config/seedassets/agents/research-agent.example.md`
  (the method contract without a proof obligation)
- `backend/internal/sysprompt/sysprompt.go:151` (`## Skills` bodies,
  unbounded); `~/.zbot/skills/*/SKILL.md` sizes
- Run data: `executions`, `messages` for `research-1795639221673033347-1`
- agentzero lessons 2026-09-08 (prose instead of tool calls) —
  `intent-analysis-enhancement-plan.md` §0

### Structured delegation handoffs

If an older installed `~/.zbot/agents/research-agent.example.md` contains
`tools: []`, remove that line to inherit permitted work tools. An explicit
empty list disables them. Existing installed agent files are not rewritten
for this correction.

Tool-required delegates are refused before inference when they have no
permitted work tools. A completed delegate without a successful work tool
is unverified; successful tool use alone does not establish source accuracy.
Karta exposes native model tool calls and a ward-scoped shell, but does not
currently mount a separate programmatic tool-calling runtime.

The return-only handoff is a JSON receipt, not an invocation. It is persisted
against the tool result occurrence and committed with the Timeline event
after `PostToolUse`, then displayed in the Work panel. The optional response
format guidance lives in the write-once `delegation-handoff.md` registry
prompt; plain answers still work when it is absent. The delegate write-up and complete host file checks remain in the
local audit; the owning execution may read the approved result in bounded
ranges. Ordinary work events do not contain the full fold-back. A hook can
inspect the candidate receipt, but denied content and its reference are not
published as handoff detail. The existing model-request budget guard still
applies to the combined conversation; this change does not resume synthesis.

## 8. What landed for Q2b — the ADK spine (engine-adk-spine, 2026-11-27)

This section records the 2026-11-27 implementation, not the current context
policy. Later work removed automatic tool-result reduction to preserve exact
evidence. The parent still receives a bounded delegation receipt; complete
write-ups are saved separately, and delivery of those write-ups with fully
reauthorized source evidence remains unfinished. See
[goal run architecture](goal-run-architecture.md) and the active
`goal-execution-optimization` change for current behavior and open work.

The context-budget levers of §4 ship as middlewares on the Eino ADK spine
(`engine_loop: adk`, the default; the legacy loop stays selectable for one
soak cycle). Each lever is a test-pinned mechanism, measurable per step
through the per-step usage on rows (§3a):

| Lever (§3a number) | Mechanism | Knob |
|---|---|---|
| Tool-result caps (≈300k on the solar run) | `reduction`: results over the byte cap become a head + tail preview + a path; the original bytes offload to a per-run `os.Root` and re-read in byte ranges via `karta_read_file` | `compaction.tool_result_cap` (12 KB) |
| Skills injection (≈70k) | `skill`: the recommended skills load on demand through `karta_skill` (names in the prompt, bodies only when called) | `skills.injection: progressive` |
| Child + root compaction | `internal/compaction` behind `domain.Compactor` (instruction kept, old messages summarized, recent model-facing exchanges retained), bridged by the spine; each pass a `compaction_triggered` event | `compaction.max_context_tokens − reserve`; `compaction.summarizer` (D4) |
| Delegated output | The parent gets a capped preview, outcome and complete receipt/advisory metadata. The full fold-back stays in the Timeline and SQLite. `karta_read_delegation` can read bounded chunks of an authorized result by durable occurrence, including on a later turn. Both loops replay the post-hook projection, not raw rows. Old rows without a projection and incomplete tool batches remain in the audit record without replaying raw bytes to the model. | Delegation previews use at most 12 KiB or the smaller configured tool-result cap. |
| Request preflight | The final ADK request (including tools) and the summarizer's own input are checked against estimated model-specific budgets. A local rejection is recorded before dispatch; it is distinct from a provider error and does not retry a model call or rerun tools. | Lower of the model context estimate and the configured ceiling, less the output reserve. |
| Reasoning effort (≈20k completion) | `reasoning_effort` per agent rides every model call (`low`, `medium`, `high`, `none`) | agent frontmatter; builder seed `low` |
| Delegation as context isolation (≈500k) | children run on the spine with the same levers; one task tool per agent (`delegate_<agent>`) | `delegation.max_depth` (1 — the hold) |

**Measured on the live stack (2026-11-27, zai/glm-5.3-flash):** a
5-model-call research run with one delegation cost 64.2k prompt / 930
completion tokens in 17 s (root 40.8k in, analyst 1.9k, child 21.5k /
21 out). The child's entire bill was a quarter of the root's two steps —
delegation isolates context as designed. What the run also shows: the
FIXED overhead per step is still ≈20k tokens for a ward-hosted root (the
ward packet plus ~20 tool schemas, 9 of them the live brave-mcp plane) —
the caps and skills act on history growth and the skills section, not on
schema cost. Role-scoped tool menus (G9, S3) are the lever for that.

**Worked example (2026-11-27, zai/glm-5.3-flash, cap on):** "read
sources/solar-articles3.json (91 KB) and tell me in three lines what it
contains" — the `read` row kept all 90,925 bytes; the next model call cost
15,608 prompt tokens (+3.1k for the capped notice) where the legacy loop
would have carried ≈23k (+20k), and the model then ran a `python3 -c
"import json…"` to extract the structure instead of paging the dump. The
whole run: 58.2k prompt / 737 completion / 14 s.

**Solar re-measurement (2026-11-27, run):** 9 steps / 255,920 prompt /
15,754 completion / 2 m 45 s on the spine — but the ward still held the
previous run's deliverables and the model VERIFIED and refreshed them instead
of researching from scratch, so the total is not comparable to §3a's 983k;
comparable: step-1 overhead 12,165 vs 13,608 (−10.6%, skill bodies out,
per-agent delegation schemas in) and the cap on a 24.7 KB read (the next step
grew +7.4k for two reads where the legacy loop would have added ≈8.7k; the
original run's five 25–38 KB dumps would have saved ≈300k). The from-scratch
comparison needs a fresh topic in a new ward.

**To re-measure the solar run against §3a:** the original goal (from the
session `research-1795696099774376404-1`):

> Research the current state of India's solar module manufacturing as of
> November 2026: domestic module and cell capacity (GW) by producer, the
> PLI scheme allocations and their commissioning status, the import duties
> and domestic-content rules affecting Chinese cells, and the module price
> trend over the last 12 months. Cross-check every capacity figure against
> at least two sources and flag any that disagree. Then write a briefing
> with a capacity-timeline chart and a risk table, saved in the ward as
> outputs/solar-india-brief-2026-11-26.md and
> outputs/solar-capacity-timeline.png, with the sourced evidence in
> sources/solar-evidence-2026-11-26.md — every claim in the evidence file
> with its URL, source name and date.

`cd frontend && OUT=/tmp/karta-solar GOAL="$(cat /tmp/solar-goal.txt)" node
tests/_live/karta-live.mjs` (paste the goal into that file; ~10–20 min on the
default model), then read the per-step usage straight from the store:

    python3 - <<'EOF'
    import sqlite3; c=sqlite3.connect('file:~/.zbot/data/zbot.db?mode=ro'.replace('~','/home/user'), uri=True)
    sid='<the session id the script printed>'
    for r in c.execute("select seq, role, agent, prompt_tokens, completion_tokens, length(content), tool_name from messages where session_id=? order by seq",(sid,)): print(r)
    EOF

Compare with §3a: step-1 prompt (fixed overhead), final context (983k → ?),
completion split (reasoning share), `<persisted-output>` notices, `karta_skill`
loads, `compaction_triggered` events. Operator task (2.5).
