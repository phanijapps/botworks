> 08: this is the product's vault, and it IS the seam's `domain.WardVault`
> (`seam.go`). The seven ward types it defined are now ALIASES of
> `zh/domain`'s — 06 copied them from here; there is one definition. The
> per-session host and tools live in `agent-jk/wardtools`; the provider
> that binds vault + host is in agent-jk's main (`wards_provider.go`).

# agent-jk/wards

The ward vault: user-owned directories of documented knowledge living
OUTSIDE `~/.zbot` (default `~/Documents/wards`, overridable via
`config.yaml` `wards.vault_root`). This package is the foundation of
ward-based research (slice 1 of `docs/architecture/ward-research-exploration.md`).

## Ward v2 (intent: ward-v2-full-session)

Every ward carries the v2 homes — `.zbot/` (config.yaml identity:
name/description/last_used/agents/skills — user-owned, the daemon
touches ONLY last_used via TouchLastUsed), `wiki/` (dated knowledge),
`reports/` (run outputs by date), `apps/` (code) — alongside the v1
roles. `MigrateV2` carries existing wards additively on boot
(write-once, nothing moves); the linter treats the homes as built-in
optional nodes (legacy confs stay clean). Index exposes the v2
identity fields.

## The research archetype (28): four entries

`templates/research/` is `AGENTS.md`, `ward-conf.yaml`, `wiki/` (the
deliverable), `src/` (sources), `.attachments/` (images and files; the
linter matches it like any other entry) plus the ward's
`.zbot/config.yaml` — from the eleven-entry v1 tree. `templates_v1/`
embeds that earlier tree for comparison only:
`upgradeResearchTemplate` carries a vault's `.templates/research`
forward when every file there is still byte-identical to v1 or already
the new text (an interrupted carry resumes) and nothing is extra — not
an empty file, a directory or a symlink (the dropped pages and dirs are
removed, the changed files rewritten crash-atomically in their own
mode, the new ones seed right after); an edited template is never
touched, and none of the new entries are seeded beside its old ones —
a ward created from it lints against its own conf. An empty directory
is seeded (once v1's empty directories and our own interrupted temp
files are gone); a file where the directory belongs is left silently;
a carry that cannot write leaves the tree as it is, with a notice —
boot never fails on it. A carried tree is current: the next boot
rewrites none of its files. Every ward is never touched. `generic` keeps its canonical
starter (copied under the ward's name on creation).

## Responsibility

- **Vault resolution** — `ResolveVaultRoot(configured, daemonHome)`:
  OS-aware `~/Documents/wards` default, `~` expansion, absolute-only
  (relative is a typed `VaultRootError` naming the config field), and
  the constitution's vault exception ENFORCED — roots equal to or
  beneath the resolved daemon home are rejected, symlink aliases
  included (resolved through the deepest existing ancestor).
- **Bootstrap** — `Bootstrap(ctx, root)`: create the vault, seed archetype
  templates (`.templates/{generic,research}/`, go:embed) + `.gitignore`
  starter. Write-once: hand edits survive every re-bootstrap.
- **Index** — `Vault.Index()`: scan wards (name, archetype, conf
  presence, lint summary, canonical title). Conf-less wards are valid
  freeform wards (archetype `generic`).
- **Conf schema** — `ParseConf(raw, source)`: strict decode of the
  trimmed declarative tree (`kind: file|directory`, `match`, `required`,
  `repeat`, `format: markdown|raw`, `children`, `$ref` parse-only);
  unknown fields and semantic violations are typed `ConfParseError`s
  naming the field.
- **Linter** — `Lint(dir, name, conf)`: walk a ward's tree against its
  conf → typed findings (`missing_required`, `unexpected_entry`,
  `format_mismatch`; `{ward}` expands to the ward name; a node may name
  a dot entry — only unclaimed entries skip dot names).

## Boundaries

- Imports stdlib, `zbot/zh/domain` and `gopkg.in/yaml.v3` only (no `agent-jk/` deps today) —
  sits in the `compaction/hooks/memory/tools/wards` tier of the dependency graph;
  NEVER imports `engine/*`, `server`, or client code.
- The vault is user-owned. The management API explicitly creates, adopts,
  moves, and relinks folders. The location registry lives in the daemon
  home, and `.zbot/ward-id` carries the portable identity. Recovery checks
  that marker before relinking. Agent setup may replace only the selected
  ward’s `.zbot/` directory after explicit confirmation. The ward identity
  and known model policy survive replacement.
- **The ward's `.zbot/SYSTEM_INSTRUCTIONS.md` is its agent's definition,
  compiled** (`compiled_instructions.go`, 2026-12-22): `CompileWardInstructions`
  writes the ward's default (else only) agent's rendered persona and
  instructions into the file — at setup, at boot and on every agent change
  (the recipe's `compileWardInstructions`) — and only when the file is the
  daemon's to write (`domain.WardInstructionsReplaceable`: absent, the setup
  placeholder, or a previous compile). An operator-edited file is never
  overwritten and always wins. `ReadRunInstructions` hands a prompt the
  operator's text only (`domain.WardRulesForPrompt`): never the placeholder,
  never a compiled file — before this, a ward set up for an authored agent
  carried the placeholder "Use the selected agent's operating instructions…"
  forever (the legacy migration is for file-backed agents), and every run's
  prompt gave the model that sentence back as ward rules to follow. The
  format lives in `zh/domain` so the seeder (the server), the compiler (the
  vault) and the reader agree by construction. File-backed (`WardPrompt`)
  agents are not compiled: their instructions ARE the ward file.
- Runtime file paths are ward-relative. The engine reads `.zbot/SYSTEM_INSTRUCTIONS.md`, legacy agent prompts,
  and shared guidance through `domain.WardRuntimeFiles`. The daemon writes
  approved prompts on agent save and projects completed work into daily
  history without a model call.
- Like `agent-jk/registry`, the package owns plain filesystem scans;
  I/O entry points still take `ctx` first (go-rules 2.2) and check
  cancellation between entries — individual os calls are not
  cancellable, boundaries are. No eventbus emission — read-only listing,
  no agent steps, tool calls, or hook decisions happen here.

## Key entrypoints

`ResolveVaultRoot`, `DefaultVaultRoot`, `Bootstrap`, `Open` →
`(*Vault).Index()` / `(*Vault).Detail(name)`; `ParseConf`; `Lint`.

- `Conf.Raw` (yaml:"-") carries the parsed conf's source text — the
  hosting digest fingerprints it so any external edit is detectable.

`setup_inspection.go` checks destinations without writing. `setup_transaction.go` stages runtime changes, journals them under the daemon home, and rolls back interrupted setup before legacy registration. The daemon holds the ward mutation gate through setup and manifest publication.

Explicit result saves use the product vault writer in `result_files.go`: only a stored card may be exported to its registered ward, under `outputs/<message-id>.json`. The writer contains the path, publishes atomically and refuses different existing contents.

Ward setup confirmation recognizes a durable completed operation even after later agent edits. Strict replay continues to require the original manifest digest.
