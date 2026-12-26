# config-plane

## MODIFIED Requirements

### Requirement: Engine run path and context budget knobs
The daemon config SHALL strictly decode: `engine_loop` (`adk` | `legacy`,
default `adk` after the migration slice — `legacy` during the transition),
`skills.injection` (`progressive` | `bodies`, default `progressive`), and
under `compaction`: `summarizer` (optional qualified `provider/model` for
in-run summaries; empty = the run's own model) and `tool_result_cap`
(size in BYTES; absent = 12 KB). Unknown values SHALL hard-fail (strict
decode). `engine_loop` and `skills.injection` are read by the eino build
only: an einohand build still decodes them strictly (an invalid value
fails load) and ignores them — `engine_loop` with a boot-time notice —
because einohand has one run path and no skill tool until change 20.

#### Scenario: The run path is selectable
- **WHEN** config sets `engine_loop: legacy`
- **THEN** the eino build constructs the engine with the legacy loop and runs behave as before the migration
#### Scenario: Skills injection is revertible
- **WHEN** config sets `skills.injection: bodies`
- **THEN** engine-run prompts compose full SKILL.md bodies (the pre-migration behavior) and the skill tool is not offered
#### Scenario: An invalid value fails loudly
- **WHEN** config sets `engine_loop: spaghetti`
- **THEN** startup fails with a strict-decode error naming the field
#### Scenario: The einohand build ignores the run path
- **WHEN** the einohand build starts with `engine_loop: legacy`
- **THEN** it starts, logs that the key is not read by this build, and
  runs on its one path
