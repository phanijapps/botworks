# config-plane Specification

## Purpose

The control-plane foundation: home resolution with whole-root override, first-run bootstrap that creates structure but never content, and strict config.yaml loading that hard-fails on invalid input.

## Requirements

### Requirement: Home resolution with whole-root override

The config package SHALL resolve the z-Bot home in strict precedence:
flag override, then `ZBOT_HOME`, then `~/.zbot` (scenario wording
below). The override SHALL relocate the ENTIRE root — `config.yaml`,
`config/**`, `data/`, `agents/`, `skills/`, `hooks/` — with no partial
overrides. The ward vault is user data outside the home
(`wards.vault_root`, the ward-vault capability).

#### Scenario: Default resolution

- **WHEN** no flag override and no `ZBOT_HOME` are set
- **THEN** the resolved home is `~/.zbot`

#### Scenario: Environment override

- **WHEN** `ZBOT_HOME=/tmp/alt` is set and no flag override is given
- **THEN** the resolved home is `/tmp/alt`

#### Scenario: Flag beats environment

- **WHEN** a flag override `/tmp/flag-home` is given and `ZBOT_HOME=/tmp/alt` is set
- **THEN** the resolved home is `/tmp/flag-home`

### Requirement: First-run bootstrap creates structure, never content

When the resolved home does not exist, bootstrap SHALL create the tree: `config.yaml` with documented defaults, the `config/{prompts,mcps,providers}/` directories, `agents/`, `skills/`, `hooks/`, and `data/`. The ward vault is created separately by the wards package, outside the home. Bootstrap seeds nothing except the example roster (agents, top-level skills, persona prompts) and SHALL run the legacy-location migration (the "Legacy skills and hooks relocate top-level" requirement) before seeding.

#### Scenario: First run on a missing home

- **WHEN** bootstrap runs against a nonexistent home
- **THEN** the full tree exists with a default `config.yaml`, the example roster, and empty classic `config/{skills,hooks}/` absent

#### Scenario: Existing home is untouched

- **WHEN** bootstrap runs against a home that already has a user-authored `config.yaml`
- **THEN** that file's bytes are unchanged; the example roster MAY be seeded once (per the marker-gated seeding requirement), and no OTHER registry file is created

#### Scenario: Bootstrap is idempotent

- **WHEN** bootstrap runs twice in a row against the same home
- **THEN** the second run changes nothing

#### Scenario: Classic install migrates once

- **WHEN** a home has skills under `config/skills/` and an empty top-level `skills/`
- **THEN** the entries move to `skills/` and a later bootstrap moves nothing

#### Scenario: Hand-moved home needs no migration

- **WHEN** the top-level `skills/` already holds the user's skills and `config/skills/` is empty
- **THEN** the migration moves nothing and the registry loads the top-level skills

### Requirement: Bootstrap seeds the example roster

Bootstrap SHALL seed EXAMPLE content in exactly two places, write-once
and crash-atomically (a file is published only complete): the agent
example roster (`agents/*.example.md`) and the example prompt-craft
skills (`config/skills/<name>/SKILL.md` plus bundled `references/`).
Seeding is ONCE PER HOME, gated by a marker file: fresh homes AND
pre-marker homes (upgrades) gain their missing examples; a failed
seeding run leaves no marker so the next bootstrap retries the missing
files. After the marker exists, bootstrap seeds nothing — user edits
survive byte-for-byte and a deleted example is NOT recreated. Seeded
skills SHALL parse under the strict SKILL.md loader. The intent-analyst
system agent (`agents/intent-analyst.md`) is seeded once per home under
its OWN marker, so already-marked homes receive it on upgrade exactly
once and a user edit or deletion of it is final.

#### Scenario: User-owned examples survive re-bootstrap
- **WHEN** a user edits or deletes a seeded example agent or skill and
  bootstrap runs again
- **THEN** the edit is preserved byte-for-byte (edited files) and the
  deleted example is not recreated

#### Scenario: Seeded skills load cleanly
- **WHEN** the registry loads a freshly bootstrapped home
- **THEN** every seeded skill parses under the strict SKILL.md loader
  (name + description frontmatter) with zero load errors

#### Scenario: The analyst seeds once per home
- **WHEN** bootstrap runs on a home that already carries the roster marker
- **THEN** `agents/intent-analyst.md` is published once; a later edit or deletion survives every further bootstrap The research and builder agent seeds carry the honesty contract (`require_tool_use: true` plus the "never describe a step you did not take" clause); homes seeded before it gain it ONCE under their own marker, and only when the user's copy is still byte-identical to the earlier seed — edited copies are never touched.

#### Scenario: Unmodified research/builder seeds upgrade once
- **WHEN** bootstrap runs on a home whose research-agent and builder-agent files are byte-identical to the pre-honesty seeds
- **THEN** both are replaced with the honesty-contract seeds once and the marker drops; a user-edited copy is left untouched

### Requirement: Strict config loading hard-fails on invalid input

Loading `config.yaml` SHALL strictly decode known fields and reject unknown keys. An absent file after bootstrap, invalid YAML, or unknown key SHALL produce a startup error naming the file, position, and offending key — the loader SHALL NOT fall back to defaults or regenerate the file.

#### Scenario: Unknown key rejected

- **WHEN** `config.yaml` contains a key outside the schema
- **THEN** loading fails with an error naming the unknown key and the file

#### Scenario: Invalid YAML rejected

- **WHEN** `config.yaml` is not valid YAML
- **THEN** loading fails with the parse error and file path

#### Scenario: Valid config loads

- **WHEN** `config.yaml` is valid with known keys
- **THEN** loading succeeds and returns the typed configuration

### Requirement: Directory tree self-heals

Loading with an existing home SHALL recreate any missing subdirectory of the control plane (`config/{prompts,mcps,providers}`, `agents`, `skills`, `hooks`, `data`) without touching any existing file.

#### Scenario: Partial home is repaired

- **WHEN** the home exists but `skills/` and `data/` are missing
- **THEN** both directories are recreated and no file changes

### Requirement: Provider list in config.yaml

The config schema SHALL accept a `providers` list whose entries carry `name`, `type`, `base_url`, and an optional `api_key_env` (environment references only; the keyring marker is not valid in this file). Loading validates every entry and rejects the file with a startup error naming the file and the offending entry; an absent key loads as an empty list. The file stays user-owned — provider management never writes it; managed files under `config/providers/` merge after this list.

#### Scenario: Absent providers key is valid

- **WHEN** `config.yaml` has no `providers` key
- **THEN** loading succeeds with an empty provider list

#### Scenario: Duplicate provider names rejected

- **WHEN** two entries declare the same `name`
- **THEN** loading fails with an error naming the file and the duplicated entry

#### Scenario: Unsupported provider type rejected

- **WHEN** an entry declares a `type` other than `openai-compatible`
- **THEN** loading fails with an error naming the file and the entry's type

#### Scenario: Invalid base URL rejected

- **WHEN** an entry's `base_url` is empty, not absolute, or not http(s)
- **THEN** loading fails with an error naming the file and the entry

#### Scenario: Base URL includes the API root

- **WHEN** an entry's `base_url` omits the provider's version prefix (for example `http://localhost:11434` instead of `http://localhost:11434/v1`)
- **THEN** loading succeeds and the configured value is used as-is; discovery appends only `/models`

#### Scenario: Managed sources coexist

- **WHEN** `config.yaml` declares providers and files exist under `config/providers/`
- **THEN** both load together per the provider-management capability and `config.yaml` is never rewritten

#### Scenario: Keyring marker rejected in config.yaml

- **WHEN** a `config.yaml` entry carries `api_key: keyring`
- **THEN** loading fails naming the entry

### Requirement: Server address is loopback only

The daemon SHALL default `server.address` to the loopback and SHALL treat a wider bind — a wildcard (`0.0.0.0`, `::`, `:port`'s empty host) or a non-loopback IP — as an explicit operator opt-in, logged with the file and the address; a hostname other than `localhost` is a startup error (memory-browse-exposed: the code always accepted the opt-in; the spec claimed otherwise).

#### Scenario: Wildcard address rejected

- **WHEN** `config.yaml` sets `server.address` to `0.0.0.0:8787` or a non-loopback host
- **THEN** loading fails with an error naming the file and the address

#### Scenario: Loopback addresses accepted

- **WHEN** `server.address` is `127.0.0.1:8787`, `[::1]:8787`, or `localhost:8787`
- **THEN** loading succeeds

### Requirement: Legacy skills and hooks relocate top-level

Bootstrap SHALL relocate legacy `config/skills/` and `config/hooks/`
entries into the top-level `skills/` and `hooks/` roots, one entry at
a time: an entry whose destination already exists is LEFT in place
(never overwritten, stays inert); otherwise it moves up. The
migration is naturally idempotent (empty or absent legacy dirs are a
no-op) and recognizes a hand-moved home as complete. Empty legacy
directories are left in place.

#### Scenario: Classic install migrates once

- **WHEN** a home has skills under `config/skills/` and an empty top-level `skills/`
- **THEN** the entries move to `skills/` and a later bootstrap moves nothing

#### Scenario: Hand-moved home needs no migration

- **WHEN** the top-level `skills/` already holds the user's skills and `config/skills/` is empty
- **THEN** the migration moves nothing and the registry loads the top-level skills

#### Scenario: Conflict never overwrites

- **WHEN** a legacy skill name also exists at the top-level root
- **THEN** the top-level copy stands and the legacy copy stays untouched

### Requirement: Skill frontmatter tolerates packaging keys

The strict SKILL.md loader SHALL accept — and ignore — the packaging keys `license`, `metadata`, and `allowed-tools` alongside `name` and `description`. Unknown keys beyond this sink set remain load errors.

#### Scenario: Raw operator skill loads

- **WHEN** a skill carries `license` and `metadata` frontmatter keys
- **THEN** it loads with its name and description and no load error

#### Scenario: Unknown key still rejected

- **WHEN** a skill carries a frontmatter key outside name/description/license/metadata/allowed-tools
- **THEN** loading reports a load error naming the key

### Requirement: Engine run path and context budget knobs
The daemon config SHALL strictly decode: `engine_loop` (`adk` | `legacy`,
default `adk` after the migration slice — `legacy` during the transition),
`skills.injection` (`progressive` | `bodies`, default `progressive`), and
under `compaction`: `summarizer` (optional qualified `provider/model` for
in-run summaries; empty = the run's own model) and `tool_result_cap`
(size in BYTES; absent = 12 KB). Unknown values SHALL hard-fail (strict
decode).

#### Scenario: The run path is selectable
- **WHEN** config sets `engine_loop: legacy`
- **THEN** the daemon constructs the engine with the legacy loop and runs behave as before the migration
#### Scenario: Skills injection is revertible
- **WHEN** config sets `skills.injection: bodies`
- **THEN** engine-run prompts compose full SKILL.md bodies (the pre-migration behavior) and the skill tool is not offered
#### Scenario: An invalid value fails loudly
- **WHEN** config sets `engine_loop: spaghetti`
- **THEN** startup fails with a strict-decode error naming the field

### Requirement: Alaya extension directory
`config.yaml` SHALL accept `alaya.extension_dir` — an absolute path to the directory holding the vendored LadybugDB extension files — and the daemon SHALL load them from there first, before looking next to its own executable and in the working-directory walk. A relative value SHALL be a load error.

#### Scenario: A daemon installed away from the checkout
- **WHEN** `alaya.extension_dir` names the directory that holds `libfts.lbug_extension` and `libvector.lbug_extension`
- **THEN** the daemon starts from any working directory and its recall pipeline has both lanes

#### Scenario: Relative is an error
- **WHEN** `alaya.extension_dir` is a relative path
- **THEN** config loading fails with a message naming the key

### Requirement: Derived caches live under the home
The daemon's embedding model cache SHALL live under the daemon home's data directory (`<home>/data/cache/fastembed`), never under the user's `~/.cache`, and the setup tool SHALL warm it there. The tokenizer library creates its cache directory at its own package init; `zbot daemon start` SHALL pin it under the home through the library's environment variable, so a daemon the CLI launches leaves nothing under `~/.cache`.

#### Scenario: The embedding cache follows the home
- **WHEN** the daemon runs with `ZBOT_HOME` set to a fresh directory
- **THEN** the embedding model cache is looked up under `<home>/data/cache/fastembed` and nothing of the daemon's is written under `~/.cache/fastembed`

#### Scenario: A CLI-launched daemon leaves no tokenizer trace
- **WHEN** `zbot daemon start --home <dir>` launches the daemon
- **THEN** the tokenizer library's cache directory is created under `<dir>/data/cache/tokenizer` and not under `~/.cache`

#### Scenario: The setup tool warms the same place
- **WHEN** the embedding setup tool runs with the same home for the default embedding model
- **THEN** the daemon finds the warmed model there and its embedding producer is on

### Requirement: Alaya configuration section

The memory + knowledge configuration SHALL live under the `alaya:` key of `config.yaml` (`provider`, `embedding`, `recall`, `extension_dir`). The loader SHALL remain strict, and a config file carrying a former key — `khosha:` or `chitta:` — SHALL fail to load with a message naming the rename. No alias SHALL exist.

#### Scenario: The old keys name the rename
- **WHEN** `config.yaml` carries a `khosha:` section (or a `chitta:` one)
- **THEN** loading fails with a message that it was renamed to `alaya:`

#### Scenario: The new key loads
- **WHEN** `config.yaml` carries an `alaya:` section with a `recall` block
- **THEN** the daemon starts with those recall settings applied

### Requirement: The compaction prompt is seeded once

Bootstrap SHALL seed `prompts/compaction.md` with the operator's format in the operator's chosen format on a fresh or marked home. It SHALL NOT overwrite an edited file, and it SHALL NOT recreate a file the operator deleted. Loading a user-edited `compaction.md` SHALL affect only the summarizer's notes and SHALL NOT change the original system prompt, tool definitions, or authorization.

#### Scenario: A fresh home receives the default format
- **WHEN** bootstrap runs on a fresh home
- **THEN** `compaction.md` exists with the default format

#### Scenario: The operator edits or deletes the prompt
- **WHEN** the operator edits or deletes `compaction.md` and restarts
- **THEN** the edited content is kept, or the file stays absent, and compaction falls back to the built-in instruction when absent

### Requirement: Session state reaches the user through the event stream, not model-reachable files

Karta SHALL NOT write session-state exports under any path a ward file tool or shell can reach. Users read feeds through the Timeline and SSE stream, which carries every post, follow, repost, pin, and close as a metadata-only event. A future on-disk export requires filesystem confinement of the ward shell first.

#### Scenario: A shell-enabled agent cannot read another agent's feed
- **WHEN** an agent with ward shell or file tools lists the daemon home
- **THEN** no exported feed file exists to read; feed content is available only through `read_feed` under the follow rules

#### Scenario: The user reviews a session's shared record
- **WHEN** the user opens the session's Timeline
- **THEN** every shared-feed mutation is visible in order with its actor and cited post
