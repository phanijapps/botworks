# einohand-engine

## ADDED Requirements

### Requirement: Discovery carries a verb's arguments

`karta help` SHALL list every verb the run may use, each with a one-line
summary of what the capability does, and SHALL say how to see a verb's
arguments. `karta help VERB` and `karta VERB --help` SHALL answer with the
capability's description, its input schema and an example derived from that
schema — all read from the run's live inventory — and SHALL execute no
capability and run no hook. `--help` SHALL be recognised before a verb's
arguments are validated, so asking for help is never a parse error; a help
request that carries anything else SHALL be the typed `invalid_input`
refusal. `karta --help` and `karta help --help` SHALL be `karta help`. A
family's help (`karta help memory`, `karta memory --help`) SHALL list the
family's verbs. A blank verb SHALL be the typed `invalid_input` refusal,
never a panic. A no-argument verb given words SHALL be the typed
`invalid_input` refusal. The schema a help text prints SHALL be one JSON
object. A parse-time refusal about a verb's
arguments SHALL name `karta help VERB`. The `bash` description SHALL say
that `karta help VERB` shows a verb's arguments.

#### Scenario: Help lists what this run may use, with a line each

- **WHEN** the model sends `karta help` in a run offered `memory_recall`
  and `memory_remember`
- **THEN** each line names a verb and a one-line summary of its capability,
  no other capability is named, and the last line says to run
  `karta help VERB` for a verb's arguments

#### Scenario: A verb's help is its schema

- **WHEN** the model sends `karta help memory remember`, or
  `karta memory remember --help`
- **THEN** the answer names the verb, the capability's description, the
  schema's `observations` key and its `{kind, content}` items, and an
  example `{"observations":[{"kind":…,"content":…}]}`, and no capability
  runs and no hook sees anything

#### Scenario: Asking for help is not a parse error

- **WHEN** the model sends `karta memory remember --help`
- **THEN** the result is the verb's help, not an `invalid_input` refusal

#### Scenario: Help with anything else is refused

- **WHEN** the model sends `karta memory remember --help --json {}`
- **THEN** the result is the typed `invalid_input` refusal and nothing runs

#### Scenario: Help about help, a family alone, a blank verb

- **WHEN** the model sends `karta --help`, `karta help --help`, `karta memory`,
  `karta ' ' --help`, or `karta memory history foo`
- **THEN** the first two are `karta help`; `karta memory` is `not_available`
  naming `karta help memory`; the blank verb and the words after a
  no-argument verb are `invalid_input`; nothing runs and nothing panics

#### Scenario: A verb the run lacks, a later verb, an unknown verb

- **WHEN** the model sends `karta help memory remember` in a run without
  that capability, `karta help skill`, or `karta help nosuch`
- **THEN** the answers are the typed `not_offered`, `not_available` (naming
  the change) and not-a-Karta-command refusals, and nothing runs

#### Scenario: A refusal says where the arguments are

- **WHEN** the model sends `karta memory remember` without `--json`,
  `karta memory remember --json [1]`, `karta memory history foo`, or
  `karta memory recall` without its word
- **THEN** each typed `invalid_input` refusal names the verb's
  `karta help VERB`

#### Scenario: The replay of the sample session

- **WHEN** the ten commands of `sample-quiz-session` are sent in
  order to a run whose `memory_remember` validates as alaya does
- **THEN** the help round that was a refusal is the schema, the array
  refusal names `karta help memory remember`, and the documented shape
  `{"observations":[{kind, content}]}` is accepted on its first use
