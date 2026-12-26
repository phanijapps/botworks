# registry

File-driven registry over the control plane: prompts, agents, skills,
hooks, and MCP manifests loaded from the config tree into immutable
snapshots, plus the write paths (CRUD) for the three managed kinds —
agents, MCPs, and skills. Imports `domain` (hook event names) and stdlib +
yaml/fsnotify; sits beside `config` in the dependency graph — the
daemon wires `config.Paths` into `registry.Dirs`, registry never
imports config.

- Nothing hardcoded: an empty config tree is an empty registry with zero
  errors. One bad file never blocks the rest — failures are per-file
  `LoadError`s carrying paths.
- Readers get whole snapshots (`atomic.Pointer` swap on reload); no reader
  ever sees partial state. `Errors()` returns the latest per-file load
  errors, coherent with the current snapshot (swap-despite-errors: an
  entry whose file no longer loads is absent, its error names the file).
- Formats: prompts `*.md` (Go text/template, stem = name); agents
  `*.yaml` only (single canonical YAML format; leftover `.md`/`.yml`/`.YAML`
  files surface as explicit `LoadError`s; `ValidateAgentFolder` enforces Rule 1
  containment outside and not ancestor of Karta home); skills
  `<dir>/SKILL.md` (Agent Skills frontmatter); hooks `*.yaml` (six-event
  enum, compiling matcher, required command); mcps `*.yaml` (stdio
  and/or streamable-http — at least one transport, both is a valid
  dual-transport server). Skill frontmatter decodes into a DTO whose
  `path` field is a sink: authored paths are ignored, `SkillSpec.Path`
  is always the directory walk's value. Duplicate names (agents, hooks,
  mcps, skills) are reported and the lexicographically first file wins
  (`Snapshot.AgentConflicts` records conflicting agent files so mutations
  refuse ambiguous targets). Kinds are capacity-bounded (agents 256,
  mcps 128, skills 2048): overflow files get load errors, so API lists
  are complete within the bound.
- Write paths (mutate.go + mutate_agent.go / mutate_mcp.go / mutate_skill.go /
  schedules.go / mutate_files.go): `Create/Update/Delete` for agents
  (immutable name, `*[]string` tri-state preservation for `tools`/`mcps`,
  `ErrProtected` on system agents), MCPs, and skills under `reloadMu`.
  `CreateMCPFromKey` is the import create: `Slugify` (the one
  normalizer, exported) turns the pasted key into the stem and
  duplicates (snapshot name, occupied target path, same-paste slug
  collisions) are checked BEFORE capacity.
  Skill edits are full replaces (body required) preserving bundles;
  skill rename moves the directory with rollback compensation; skill
  delete removes the whole directory (bundles included, by design).
  `SkillDetail` is a pure read (no publishing side effects).
- The single publication path (`reloadKindLocked`) emits the WHOLE-KIND
  diff: mutation results, external edits absorbed by a racing reload,
  and failure residuals each notify exactly once; no-diff reloads (a
  mutation's own watcher settle) emit nothing.
- Hot-reload (`Watch`): recursive fsnotify, 150ms path-keyed debounce,
  classify by re-reading disk, whole-kind rebuild + diff, subscriber
  callbacks (via `Registry.Subscribe`). Registry changes are in-process
  notifications, not timeline events.
- Key entrypoints: `New`, `LoadAll`, `Snapshot`, `Errors`, `Subscribe`,
  `Watch`, `CreateMCP`/`UpdateMCP`/`DeleteMCP`,
  `CreateSkill`/`UpdateSkill`/`DeleteSkill`/`SkillDetail`.
- Schedules (schedules kind): cron-expressed goal runs under config/schedules — loader + CRUD in schedules.go; capacity 128
- `AgentSpec.RequireToolUse` (`require_tool_use: true`, optional, strict
  decode in both forms): the engine nudges a run under the agent once
  when its first answer uses no tools — the research and builder seeds
  declare it (delegation-truthfulness).
- `required_tool_groups` is an optional list of lists of exact tool names.
  Each group requires one permitted, mounted tool before a child starts,
  and one successful post-hook-approved invocation before its outcome can
  be marked successful. For example, `[[search_a, search_b]]` permits
  either search implementation; it never overrides `tools: []`.
- An agent may set `max_output_tokens` (1–131072) when its selected
  OpenAI-compatible provider supports `max_tokens`. It bounds each model
  response, not a separate reasoning budget; absent means provider default.
- System-role agents (`system.go`): `IsSystemAgent` holds the reserved
  host-run names (`intent-analyst`). They are ordinary roster entries
  (Settings lists them; the file is user-owned) but the engine never
  offers them for delegation and the intent wrapper never lists them in
  its own catalog packet.

- `AgentSpec.ReasoningEffort` records the default effort for a pinned
  model. A missing value uses the provider default. Registry validation
  accepts the known effort levels, while model capability validation is
  owned by the daemon and engine. Conversation choices for that model
  override the agent default.

## Agent roles

Agent YAML can declare `type: ward` or `type: companion`. Omitted types resolve
as companions without a file rewrite. Ward agents need a ward name and can mark
themselves `ward_default: true`. Mutations reject a second default. A duplicate
from an external edit is diagnosed and makes default resolution fail until
corrected. The daemon validates ward existence through its vault, and reserved
system names stay outside root and delegation eligibility.

## The skill index (34)

`skillindex.go`: `SkillEntry` (name, description, location, source, content hash, the person-only flag, shadowing, and the two semantic fields 35b's writer fills), `ScanSkillDir` (a directory of skill directories — a missing SKILL.md is not a skill, a malformed one is reported), `WithUserPrecedence` (a user skill shadows a ward skill of the same name), `Rows` (the FreeHand `<skills>` body: a first line that names `karta skill search` whatever the row count (35c), at most `RowsMax` rows, the ward's first, a footer for the rest), `WriteSkillIndex` (crash-atomic, 0600). The loader records `DisableModelInvocation` from the Agent Skills `disable-model-invocation` flag.

## Skill search (35)

`skillsearch.go`: `Search(entries, query)` — a term's presence per field, weighted (name ×3, description ×2, `semantic_meaning` and `usecases` ×1; 35b's writer fills them), times a smoothed IDF; stdlib only, person-only and shadowed skills never offered; `ListRows` (a list: the introduction + every row, uncapped), `PlainRows` (the rows alone), `CarrySemantic` (the semantic fields survive a rescan while source, location and content hash match). `Rows` (the prompt) caps at `RowsMax` (16), the ward's first, with a footer naming `karta skill search`.

## The semantic fields' writer (35b)

`skillsemantic.go`: `SemanticWriter` fills the index's empty `semantic_meaning`/`usecases` — one completion per skill version, in the background. Its seams are `Pick` (the model, asked per drain) and `Ask` (one completion); boot names the model and places the call. `Ensure(rows)` is what a run's rows call: a non-blocking check that starts a drain; one drain at a time (callers coalesce, rows queue — a drain that finds no model drops them: every run offers its rows again), stopped by the daemon's context. `mergeSeenSkills` adds a skill installed since boot and replaces an edited version; `SemanticPrompt` sends the first 4 KiB of SKILL.md; `ParseSemantic` reads the answer's JSON object — every balanced brace span is tried (strings respected), and of the objects carrying a `semantic_meaning` the last wins, each decoded fresh — and cuts, never refuses, overlong text. A writer without a context is no writer (`Enabled` requires the daemon's `Ctx`; it starts none of its own). A skill version is asked about once per daemon start (`attempted`, keyed by content hash); the index file is the cache across starts (35's carry).

**An MCP server's description (36).** A manifest may carry `description:` — the operator's one line on what the server is for, shown in the first prompt's `<mcp>` section. `MCPSpec.Description` loads with the spec (the strict decoder knows the key) and `marshalMCP` writes it back, so the registry's own rewrite never drops it; the server keeps the manifest's current line through an API update whose body cannot carry one (a PATCH) or whose paste mapper drops it (an edit-as-JSON replace) — `keepMCPDescription`; empty writes no key.

Shared Agent Skills load as a read-only fallback beneath managed skills. The registry watches the optional root, refreshes on inventory reads, and refuses mutations targeting shared packages.
