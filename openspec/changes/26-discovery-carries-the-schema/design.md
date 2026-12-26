# Design

## D1 — `--help` is a help request, recognised first

`Command` gains `Help bool`. In `Parse`, a lone `--help` right after the
first word (`karta memory --help`, `karta memory recall --help`) sets it
**before** the two-word family glue and before `validateVerb`, so it is
never a parse error; anything else on the line with it is
(`--help takes no other arguments`). `karta help VERB…` stays the verb
`help` with the verb's words as its arguments. `karta --help` and
`karta help --help` are `karta help`. A family alone (`karta memory`) is
`not_available` naming its list. A blank verb (`karta ' ' --help`,
`karta help ' '`) is `invalid_input` — before this change the first
panicked the run (review round 1, P1; `karta ' ' x` panicked on `main`
too). A no-argument verb given words (`karta memory history foo`) is
`invalid_input` — its help says "none" (pre-existing on `main`: the words
were ignored and the tool ran).

*Alternative:* a `--help` flag on every verb's grammar. *Rejected:* three
grammars to keep in sync; one token, one meaning.

## D2 — The help text is the inventory the engine already holds

`karta help` lists one line per verb this run may use — verb, then the
tool's description's first sentence, whitespace-collapsed, bounded to 160
characters — and ends `Run \`karta help VERB\` for a verb's arguments.`
`karta help VERB` (and `VERB --help`) prints:

```
karta memory remember --json {…}
Remember a bounded batch of observations about the user or their world; …
Arguments — the JSON object after --json:
{ the tool's schema, compact, each leaf on one line, bounded to 6 KiB }
Example: karta memory remember --json '{"observations":[{"kind":"fact","content":"…"}]}'
```

A positional verb states its word (`QUERY`, one word or quoted, sent as
`{"query": QUERY}`) and that `--json {…}` passes an object through; a
no-argument verb says so. The example is derived from the schema with
stdlib JSON only: each `required` property of an object, one item of an
array, an enum's first value, `"…"` for a string, `1` for a number.

A family (`karta help memory`, `karta memory --help`) lists its verbs the
way `karta help` does. A later verb names its change (`not_available`); a
verb the run is not offered is `not_offered`; an unknown verb says it is
not a Karta command. None of these reaches a hook or a tool.

*Alternative:* teach `helpText` per verb by hand. *Rejected:* a second copy
of every schema; the engine holds the first.

## D3 — Refusals teach, in the tool's own terms

The parse-time refusals keep their codes and say where the arguments are:
`… takes --json {…} — run \`karta help memory remember\` for what it takes`
and `--json payload is not a JSON object — it must be one object; run
\`karta help memory remember\` for what it takes`. The object rule stays: a
tool's arguments are one JSON object (the OpenAI-style function call), and
the example in D2 shows the array under its key.

## D4 — alaya names the accepted shape

`errUnrecognizedObservations` becomes `observations: pass
{"observations":[{"kind":"fact","content":"…"}]} — an array of {kind,
content} objects under observations`. `DecodeAlayaWrite` appends the
payload's own top-level JSON field names to an unknown-field error
(`this payload takes: observations`), read by reflection from the struct
it decodes into — stdlib-only, no schema duplication. Both builds gain.

## D5 — The description points at the verb's help

The `bash` description keeps its 19 shape and adds one clause: `` `karta
help VERB` (or `karta VERB --help`) shows a verb's arguments. ``

## Risks

- **Help output size.** `karta help` grows by one clause per verb (8 verbs
  today); a verb's help is bounded (description 400, schema 6 KiB). The
  model asks for a verb's help only when unsure.
- **A derived example is a shape, not a valid payload.** `"…"` content and
  the first enum value are valid for every current tool; a tool whose
  schema needs more gets it from its own description, which is printed
  above the schema.
- **A help round is a tool row.** Unchanged from 19: `bash` with the help
  text, no hook, no capability — the transcript shows the model read it.
