# config

Control-plane foundation: home resolution, first-run bootstrap, strict
`config.yaml` loading. Imports stdlib + `yaml.v3` + `shards/engine/noclobber` (the shared no-replace move); sits above `domain`
in the dependency graph (nothing here imports registry/eventbus/engine).

- Resolution precedence: `--home` flag > `ZBOT_HOME` env > `~/.zbot`. The
  winner relocates the whole root. All paths derive from `config.Paths`.
- Bootstrap is create-only: default `config.yaml` written with `O_EXCL`
  (never overwrites), registry dirs, idempotent; fresh and pre-marker homes seed the example roster once — six agent examples under ~/.zbot/agents and five prompt-craft skills under the top-level ~/.zbot/skills (seedassets.go: marker-gated, crash-atomic link publish; after the marker, deletions stick; never over a migration or user files).
- Loading is strict and hard-fails: unknown keys, invalid YAML, and absent
  files are errors naming the file — never a fallback to defaults.
- `providers:` (optional list, absent = empty): one entry per model
  provider — `name` (unique), `type` (only `openai-compatible` today),
  `base_url` (absolute http(s), the provider's API root used **verbatim**,
  version prefix included, e.g. `http://localhost:11434/v1` — consumers
  append only their path), and optional `api_key_env` (an environment
  variable NAME; the daemon reads the value at request time — secret
  values are never stored under `~/.zbot/`). The keyring marker is NOT
  valid in this file (files under `config/providers/` are the managed
  source; see shards/engine/providers). Invalid entries fail startup naming
  the file and entry.
  Optional `locality` needs `locality_endpoint`, the SHA-256 hex digest of
  type, a NUL byte, and the exact base URL; an absent or stale binding is
  treated as unknown. Managed providers can instead be configured in Settings.
  Optional `catalog` names the model-metadata catalog vendor a
  provider's models qualify against first (see shards/engine/modelsdev);
  it is carried, never judged here — an unknown id is a warning where
  the snapshot is known, never a load error.
- `model_catalog.url` (`model_catalog.go`): an absent section means the
  public models.dev catalog, `url: ""` disables the explicit refresh, and
  anything else must be https (http on loopback, for tests). Nothing
  fetches it at load; the daemon wires the refresh.
- `server.address` must be host:port. Loopback is the default and
  recommended bind (the daemon is unauthenticated); a wildcard (0.0.0.0/::)
  or LAN address is an explicit operator choice that exposes the
  unauthenticated API to the network — the request guard adapts (see
  daemon/server) and the operator owns that trust decision.
- Key entrypoints: `ResolveHome`, `NewPaths`, `Bootstrap`, `Load`, `Default`.
## Layout notes (relocate-skills-hooks)

- Skills load from `~/.zbot/skills/`, hooks from `~/.zbot/hooks/`
  (top-level; `Paths.SkillsDir`/`HooksDir`). `config/{skills,hooks}`
  are legacy: `migrateLegacySkillsHooks` (bootstrap, BEFORE ensureDirs)
  moves entries up one-by-one, never overwriting, hand-move-aware.
- Skill seeds target `paths.SkillsDir`; prompt seeds stay in
  `config/prompts/` (daemon config, not user skills).
- Agent seeds (`seedassets/agents/*.example.yaml`, 42): seeded write-once in
  canonical `.yaml` format (`system_prompt: |`). `migrateAgentFilesToYAML`
  (`agent_migrate.go`) runs crash-restartably before seeding, converting
  legacy `.md`/`.yml`/uppercase `.YAML` agent files to `<stem>.yaml` via
  `noclobber.InstallFile` and archiving originals under
  `~/.zbot/data/legacy-agents/` (never deleting user bytes; conflicts left
  in place for loud `LoadError`). Legacy `agents_v1`/`agents_v2` `.md`
  seed upgrades were retired in 42.
- The role's third version (40c, `seedassets_role_v3.go`): the shipped
  `role.md` names `karta delegate`, not the retired engines' tools; a
  home whose copy is still the v2 body (`seedassets/persona_v2/`) gets
  the new one ONCE under `.role-seeded-v3` (`upgradeRoleSeedV3`, after
  both paths, marked or not — a home whose `role.md` is the v2 body
  without its markers upgrades too) — edited copies are never touched,
  deletions stick, an unreadable one is retried, a fresh install seeds the
  new role and carries the marker.
- `delegation.max_depth` (config; an ABSENT key is 1, an explicit `0`
  turns delegation off — `rawKey` tells the two apart, 40a) is the
  operator's hold on delegation: einohand offers `karta delegate …` to a
  research root while it is above 0.
- `delegation.max_parallel_children` bounds the children one root has
  running at once (default 3, range 1–16); a further launch is refused as
  busy.
- `execution` sets goal, child and retrieval deadlines in milliseconds,
  the per-goal per-host retrieval attempt cap, and an optional model-call
  cap. Absent or zero values use defaults: 3,600,000 ms per goal,
  900,000 ms per child, 30,000 ms per retrieval and 10 host attempts;
  zero model calls means the engine's existing step cap. Request-level
  positive overrides take precedence, while child deadlines cannot extend
  the goal deadline.
- Prompt kinds (27, `promptkinds.go`): bootstrap seeds
  `config/prompts/kinds/{quick_chat,research}.yaml` write-once under
  `.prompt-kinds-seeded`, translating a non-default retired
  `system_prompt:` selection into the two kinds first
  (`SystemPromptIsDefault` tells boot to say so; 38d: the analyst's
  `intent_analysis.yaml` and `intent-plan.md` are no longer seeded —
  `migrateOneEngine` still visits an old home's file). The
  key itself is no longer read for composition. 28/31: the seeded research
  kind carries the engine's protocol (`protocol: hand-research.md` —
  wards are optional, the verbs, the four-entry layout, work by script)
  and the `budget` input, no engine prefixes; `hand-research.md` seeds
  beside the kinds under its own marker; and `migrateOneEngine` carries
  a home's kinds from the two-engine grammar line by line (eino's lines
  go, the `einohand.` ones lose their prefix, eino's shipped protocol
  yields to the engine's own with the budget beside it; an owner's other
  lines stay; a current file is never rewritten; a rewritten one keeps
  its mode). 38d: `tools.md`, `research-protocol.md`, the analyst's
  rubric and plan protocol and its system agent are no longer seeded;
  a home that has them keeps them.

- The context budget knobs live in `context_budget.go` (engine-adk-spine
  slice 1): `skills.semantic_model` (35b: optional provider/model that
  writes the skill index's semantic fields; empty = the cheapest configured
  model),
  `compaction.tool_result_cap` (legacy setting, still parsed; the daemon does not apply it under exact-evidence policy), and
  `compaction.summarizer` (optional provider/model; empty = the run's own
  model). Absent keys default; unknown values fail loudly.

**The MCP section joins a home's research kind (36).** The seeded research kind ends `- skills: $skills` then `- mcp: $mcp`. A home whose `research.yaml` still ends with the shipped dynamic tail (context, task_analysis, ward_step, skills) and names no `mcp` line anywhere gains that last line once (`migrateMCPSection`, on a marked home too; `rewriteKindFile` keeps the mode, crash-atomically). An owner-shaped file is never written — the owner adds the line.

**`compaction.freehand_models` (37).** `provider/model-id: policy` — the context policy the hand loop asks before every send, per model. Keys are qualified model ids and names single words (validated in `applyContextBudgetDefaults`, naming the key); read at boot by the composition root, a name that is no policy yet is said once and the input guard applies.

**The analyst's seeds and knobs are retired (38d).** `retired.go`: `IntentConfig` and `SkillsConfig.Injection` are parsed, never read or validated; `Config.RetiredConfigKeys()` names `engine`, `engine_loop`, `intent_analysis` and `skills.injection` for the one boot notice. `seedPromptKinds` seeds the two kinds only (no `intent_analysis.yaml`, no `intent-plan.md`); `seedExamples` writes no system agent; the `tools.md` upgrade and its embedded files are gone; `promptkinds_migrate.go` still carries a home's kinds forward. A home that already has `agents/intent-analyst.md` keeps it and hears once at boot.

Shared skill discovery defaults on for the standard OS-user daemon home and off for isolated homes. The operator choice is persisted atomically in config/skill-sources.json.
