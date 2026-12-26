# Proposal

## Why

In a sample quiz session, `karta memory remember` failed
ten times before one success, and the model spent 9 of its 12 requests
discovering a schema the engine was holding the whole time:

- `karta help` listed `karta memory remember --json {…}` and nothing about
  the arguments; `karta memory remember --help` was refused
  (`[invalid_input] … takes --json {…}`). Seven blind field probes followed.
- `{}` came back *"observations: unrecognized shape — pass an ARRAY of
  {kind, content} objects"* — and following that advice, a top-level array
  hit the karta layer's *"--json payload is not a JSON object"*. The two
  layers contradicted each other; the tool wants
  `{"observations":[{kind, content}]}`.
- An unknown field was named, the accepted fields were not.

Discovery stops at "the verb exists". Every tool's arguments are already in
`Def().ParamsJSON`; help never shows them.

## What Changes

- **`karta help` carries the arguments.** One line per verb with a one-line
  summary, and a footer. **`karta help VERB` and `karta VERB --help`** print
  the tool's description, its input schema (from the inventory the engine
  already holds) and an example derived from the schema; a family
  (`karta help memory`) lists its verbs. `--help` is recognised before
  anything else, so it is never a parse error.
- **Refusals teach.** `takes --json {…}` and `not a JSON object` name
  `karta help VERB`. The object rule itself does not change — a tool's
  arguments are one JSON object.
- **alaya's errors name the accepted shape** (both builds): a missing or
  mis-shaped `observations` names the key and the array of `{kind, content}`
  objects under it; an unknown top-level field names the fields the payload
  takes (`zh/domain.DecodeAlayaWrite`, stdlib-only).
- **The `bash` description** says `karta help VERB` shows a verb's arguments.

Quick Chat's command tool (24) inherits all of it: the parser and the
dispatch are the one path.

**Not in this change.** A tool roster in the system prompt (the owner plans
progressive loading later); skills, wards, MCP as verbs (20); the command
text on the step card (25); accepting a top-level array after `--json`.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `einohand-engine`: discovery carries a verb's arguments — `karta help`
  lists with summaries, `karta help VERB` / `karta VERB --help` is the
  schema and an example from the live inventory, and a refusal names where
  the arguments are.
- `alaya-tools`: a rejected `memory_remember` batch names the accepted
  shape — the key, the array of `{kind, content}` objects, or the fields the
  payload takes.

## Impact

`engines/einohand` (`karta_command.go`, `capability_dispatch.go`,
`bash_schema.go`), `shards/memory/alaya` (`tools.go`), `zh/domain`
(`memory.go`). No contract, no UI, no new dependency. Proven by a replay of
the sample session: the same ten commands, and the help round that was a
refusal is the schema.
