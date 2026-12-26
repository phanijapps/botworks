---
name: eino-engine-adapter
description: Implement or modify Karta's agent engine adapter built on CloudWeGo Eino — engines/einohand (the one engine; engines/eino was retired in 30) — engines are the only code allowed to import github.com/cloudwego/eino. Use when working in engines/einohand/, adding middleware, wiring ADK/TaskTool/Skill middleware, or swapping to a different agent engine.
---

# Eino Engine Adapter (engines/einohand/)

> 30 (2026-12-10): the eino engine is retired; the references below to
> `engines/eino/` describe the retired adapter. The living engine is
> `engines/einohand/` — same isolation rule, one `bash` tool.

Authority: root `AGENTS.md` and the root `AGENTS.md`. This skill operationalizes
their engine rules.

## The Isolation Boundary

- `engines/` (today `engines/einohand/`) is the **only** code that may import
  `github.com/cloudwego/eino` or `eino-ext` modules (go-rules 5.1/6.6); an engine imports
  `zh`, the capability shards and itself, and no shard imports an engine.
- Everything outside depends on `domain.AgentEngine`:

```go
type AgentEngine interface {
    Name() string
    RunGoal(ctx context.Context, req GoalRequest) (<-chan TimelineEvent, error)
    Resume(ctx context.Context, sessionID string, input UserInput) (<-chan TimelineEvent, error)
    Cancel(ctx context.Context, sessionID string) error
}
```

- Before merging, verify no other package grew an eino import:
  `grep -rn "cloudwego/eino" zh/ shards/ engines/ daemon/ agent-jk/ --include="*.go" | grep -v "^engines/"`
  must return nothing.

## What the Adapter Owns

Build the engine on Eino ADK primitives — `adk.Runner`, `deep.New`
(DeepAgents), `WriteTodos`, `TaskTool` sub-agents, `eino-ext` MCP tools, and
the `Skill` middleware — all behind `domain.AgentEngine`:

- **Goal runs and resume** stream `domain.TimelineEvent`s to the eventbus.
- **Tools** resolve from the registry: Ward-scoped FS/Shell backends
  (`shards/tools/`), MCP servers from `~/.zbot/config/mcps/*.yaml`, skills
  from `~/.zbot/config/skills/**`.
- **Middleware adapters** (each its own file, thin, no policy):
  - `middleware_compaction.go` — bridges `domain.Compactor` into Eino's
    `ChatModelAgentMiddleware` `BeforeModel` hook (see the compaction rule
    in the root `AGENTS.md`).
  - Hook middleware — routes tool calls through `domain.HookRunner`
    (`PreToolUse`/`PostToolUse`).

## Engine Swap Procedure

Swapping Eino for another framework (Google ADK Go, custom ReAct loop, …):

1. Create `engines/<new-engine>/` (its own module, `zbot/engine/<name>`)
   implementing `domain.AgentEngine` from scratch — do not copy eino
   internals; its closure is zh + the shards + itself (rule 6.6).
2. Wire it into the same engine registry/factory the server uses.
3. (Retired with the switch, 30 — `engine:` is parsed and ignored; an engine is admitted by living under `engines/` and being mounted in `daemon/boot`.)
4. Memory, compaction, hooks, wards, Timeline Tree, server, and all clients
   stay untouched. If a swap requires touching any of those, the seam is
   leaking — stop and fix the seam instead.

## Checklist Before Finishing

- [ ] No eino imports outside `engines/`; no shard imports `zbot/engine/…`
- [ ] Adapter contains no compaction policy and no hook policy (delegates to
      `domain.Compactor` / `domain.HookRunner`)
- [ ] Every step, delegation, tool call, and decision emits a TimelineEvent
- [ ] Table-driven tests with a fake LLM; never a live API call
