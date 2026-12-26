# einohand/lib

Eino-free shared engine runtime libraries inside `engines/einohand/`.

## Responsibility
Provides the local runtime primitives shared by `einohand`, `daemon/`, and
`agent-jk/wardtools` without dragging CloudWeGo Eino into any consumer:
- `store/` — SQLite sessions, executions, messages, compactions, events, catalog.
- `registry/`, `registrypiece/`, `noclobber/` — hot-reloaded agents, skills,
  hooks, MCPs, prompts, schedules.
- `config/` — `~/.zbot` bootstrap & `config.yaml`.
- `providers/`, `modelsdev/`, `modelrouting/` — provider store, keyring
  credentials, pinned models.dev catalog, local-only & context-window routing.
- `sysprompt/` — prompt kinds YAML renderer.
- `hooks/` — PreToolUse/PostToolUse/SessionEnd command runner.
- `compaction/` — framework-free context clearing & input-guard policies.
- `resourceindex/` — Alaya resource indexer.
- `seams/`, `wardtest/`, `memtest/` — engine contract suite & test fakes.

## Boundaries (enforced by `boundary_test.go`)
Zero `github.com/cloudwego/eino` (or `eino-ext`) imports anywhere under
`lib/...`. Imports only `zbot/zh`, `zbot/engine/einohand/lib/...`, and
third-party libraries — never `shards/*`, `daemon/`, `agent-jk/`, or the
Eino-coupled root engine packages.
