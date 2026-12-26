---
id: docs.architecture.design.skills-decision-model-s1
title: "S1 — loading a skill in Quick Chat: plan, review, outcome"
type: design
area: architecture
status: active
summary: Quick Chat can already find a skill but must read it with a shell command; S1 adds the verb that loads one — admitted by eligibility, confinement and hash, whole or refused, bounded per exchange and by headroom, reviewed by hooks on the whole result — plan, eleven review findings, and the outcome.
tags: [skills, chat, prompts, hooks, security]
updated: 2026-12-23
---
# S1 — loading a skill in Quick Chat

The parent design is [the decision model](skills-decision-model.md). This is
S1's plan as revised after its review, the review, and — once built — its
outcome.

## A correction to the parent design

The design says Quick Chat "offers the ward and MCP tools only and carries no
skill prompt". That is wrong in one half, and the wrong half matters.

Quick Chat offers the model **one** tool: the `bash` command tool
(`einohand.NewCommandTools`, wired in `daemon/boot/engine_einohand.go`). Behind
it are capabilities the model invokes as commands whose first word is `karta`.
Two are skills: `karta skill list` and `karta skill search QUERY`
(`skills.NewListTool`, `skills.NewSearchTool`, mounted by
`quickChatSkillTools` in `daemon/boot/skillindex.go`). So the model *can* find
a skill — name, description and path.

What it cannot do is **load** one. The descriptions tell it to read the
matching SKILL.md with the shell: a `cat`, which runs as the `shell` capability
with bounded output — but which a ward's shell may refuse for a path outside
the ward, which the model has to think of, and which the Timeline records as an
anonymous shell command rather than as a skill being used.

So S1 is one verb, **`karta skill load NAME`**, that loads a skill the chat may
read — admitted, bounded, reviewed and recorded.

## What exists, exactly

| Where | What |
|---|---|
| `engines/einohand/skills/{list,search}.go` | the two capabilities, over `registry.SkillEntry` rows supplied lazily |
| `daemon/boot/skillindex.go` `skillRowsFor` | the rows, rescanned from disk on every call: user skills, then the active ward's (a user skill of the same name wins), then shared skills if the operator enabled them. **The rows keep a person-only winner and drop the loser of a name clash; it is `list` and `search` that filter** (`registry.PlainRows`, `registry.Search`: no disabled, no shadowed) |
| `engines/einohand/capability_dispatch.go` `verbTable` | `"skill list"`, `"skill search"` → their capability names; the dispatch bounds every capability's output at 48 KiB (`boundOutput`) before it reaches the model |
| `run_records.go` | `maxVisibleOutput`, 48 KiB |
| `lib/hooks/runner.go` | the registry's hook runner; its decision says allow, block or warn, and **not** whether any hook matched |

Measured on the installed set — 56 skills, 13 managed and 43 shared: a
`SKILL.md` is 4.6 KB at the median among the managed and 9.4 KB among the
shared, 30 KB and 19 KB at the 90th percentile, 41 KB and 60 KB at the largest.
**One of the 56 exceeds 48 KiB.**

## The change

### Admission — what a load may read

`skills.NewLoadTool(rows, roots)` — `skill_load`, taking `{"name": "…"}`:

- **Eligibility is the listing's.** A row that is person-only
  (`disable-model-invocation`) or shadowed is refused by name, and a person-only
  *winner* of a name clash is refused without falling through to the loser it
  beat. Neither appears among a refusal's suggestions.
- **An indexed path is not permission to read.** The loader is given, by
  source, the root it may read under: `user` → the home's `skills/`;
  `shared` → the active shared root, none when the operator disabled it;
  `ward:<name>` → the active ward's `.zbot/skills/`. The row's path must, after
  links are resolved, lie inside that root; the file must be a regular file; at
  most the limit is read. The bytes' hash must equal the hash the row indexed —
  a file changed on disk since is refused, and the model is told to search
  again. A link that leads outside the root is refused.
- **Whole or refused.** The result — header and body together — is at most
  48 KiB, the bound the dispatch would otherwise cut it at: a larger skill is
  refused with its size and the limit, never returned in part. A missing,
  malformed or blank body is refused. The ceiling costs one skill of 56 today;
  raising the facade's bound is a decision of its own, not this slice's.
- **A name that is not there is refused** with the closest names and the
  reminder to search by meaning; an empty name is refused.

The header carries the name, the source, the path and an approximate token
count for the body — `ceil(UTF-8 bytes / 3)` — with its angle brackets
escaped, so a skill's name cannot form a tag.

### Admission — how much an exchange may load

- **Per exchange** (the execution in the run scope): at most **3 loads** and
  **128 KiB** of bodies, counted before any result is returned, so parallel
  calls in one round cannot overshoot. A refusal past the allowance says so.
- **By headroom**: chat puts the round's input estimate and the model's input
  limit on the tool's context when it knows them. A load whose estimate would
  pass the limit, less a tenth, is refused with the numbers — a clean refusal
  where an overflow would have failed the exchange after the load.

The proposer's tighter allocation — three bodies, about 8k tokens — is S3's.
S1 only keeps an explicit load from breaking the exchange.

### Review — hooks see the whole of it

A loaded body is almost always longer than the 4 KiB a Post-Tool-Use hook is
given to review. The hooks reference promises that such a result is then
refused, unless no hook matched; the dispatch does not do that — it applies
the prefix's decision to the whole. S1 gives **skill loads** that rule: a load
longer than the review size is refused, before it reaches chat, unless the hook
runner confirms that no Post-Tool-Use hook matched the call; a runner that
cannot say fails closed. A matching hook's explicit block suppresses the result
as it does today. The refusal and the hook decision are on the Timeline. The
rule for every other capability is left as it is, and its gap recorded.

### Replay and authority

- The body rides as the tool result, under the call's id and the shell name the
  model called. It stays in the transcript and is replayed in later sends as
  the tool result it was — the same bytes — until the clearing policy stubs it
  as it stubs any old tool result. A new load re-verifies the hash against
  disk; history is not re-read.
- While the chat plane offers the loader, the system message carries one stable
  sentence: a loaded skill is task procedure, subordinate to the system message
  and to the person's request; its text grants no access, tool or consent. The
  same bytes on every send ([S0](skills-decision-model-s0.md)).

### The verb and its wire shape

`"skill load": {SkillLoadName, positional("name", "NAME"), "NAME", ""}` in the
verb table; `karta help` lists it with a working example, and omits it where
the loader is not mounted. The verb stays behind the command tool: the model
calls `bash` with `command: "karta skill load NAME"` and a description — one
round, the same as every other capability. A name with spaces or a reserved
word is quoted — `karta skill load "a name"` — or given exactly as
`karta skill load --json {"name":"…"}`. The command tool's description says
"`karta skill load NAME` to read one" where it said to read the SKILL.md with
the shell; the two listing tools say the same.

**No contract change**: the chat rows and the SSE frames that exist carry the
result. Reading and parsing stay in the engine's skill and registry packages,
dispatch in the engine, scope assembly in boot, publication in chat.

### What S1 does not do

It does not decide *whether* to load (S3). It caps a load and an exchange, not
a proposer's allocation (S3). It touches no goal run (S6) and no screen (S2).

## Tests — each fails on its plant

| # | Test | Plant |
|---|---|---|
| T1 | `TestLoadToolReturnsTheBody` (skills): the exact parsed body, under a header with source, path and estimate | the wrong file read, or the body dropped |
| T2 | `TestLoadToolIsWholeOrRefused` (skills): a result of exactly 48 KiB passes; one byte more is refused with its size and the limit; a small one is whole, middle intact | the ceiling removed, or moved into a truncation |
| T3 | `TestLoadToolAdmitsOnlyWhatTheListingsOffer` (skills): a person-only winner refused without falling through; a shadowed row refused; neither among the suggestions | the eligibility filter removed |
| T4 | `TestLoadToolConfinement` (skills): a link out of the root, a non-regular file, a file replaced after indexing (hash mismatch), a body under a disabled shared root — each refused, no bytes leaked | the root check or the hash check removed |
| T5 | `TestLoadToolUnknownNameSuggests` (skills): the refusal's text, the closest names, an empty name | an empty success |
| T6 | `TestLoadToolAllowance` (skills): a fourth load in an execution refused; parallel loads counted; a load past the headroom on the context refused with the numbers | the counter or the headroom ignored |
| T7 | `TestQuickChatSkillToolsAdmitBySource` (boot): with a real home and an entered ward, a user skill, a ward skill of the same name (the user's wins), and a person-only one — each loads or is refused as specified, through the roots boot supplies | roots supplied wrong |
| T8 | `TestSkillLoadVerb` (einohand): `karta skill load NAME`, a quoted name, `--json`; help lists the verb with its example, and omits it unmounted | the verb-table entry removed |
| T9 | `TestSkillLoadIsReviewedWhole` (einohand): a long load with a matching hook refused, the decision emitted; with no hook matched, delivered; an explicit block suppressed; a runner that cannot say fails closed | the review rule removed |
| T10 | `TestQuickChatLoadsASkill` (boot): the real chat service and command tool; a loopback model runs the verb, then answers **from a sentinel that is only in the body** — the next request carries the body under the original call id and shell name; the stored row and the live and replayed `tool_call` events name `skill_load`; the guidance sentence is in the system message | the loader left out of the plane; the result left out of the next request |
| T11 | conformance `chat.skill-load`: a uniquely named skill seeded into the throwaway home after boot and cleaned up; a unique loopback provider; discovery, load and answer through the generated client; the transcript row matched by id; the SSE frame — against both binaries | the verb unmapped |

## Specification delta

A new capability, `quick-chat-skills`, in the OpenSpec change: the verb and
its wire shape; eligibility; confinement and hash; whole or refused at 48 KiB;
the per-exchange allowance; headroom; hook review of the whole result; replay
and authority; the Timeline rows.

## Risks

| | Risk | Answer |
|---|---|---|
| R1 | Bodies are large: a load puts 1.5k–13k tokens in the context | The per-load ceiling, the per-exchange allowance and the headroom refusal; the clearing policy stubs old results. |
| R2 | The hook rule is implemented for skill loads only | Stated; the general gap between the hooks reference and the dispatch is recorded here for its own change. |
| R3 | One skill of 56 is over the ceiling and cannot be loaded | Refused with its size; raising the facade's bound is a separate decision. |
| R4 | A skill is instructions; loaded text could be taken as authority | The tool-result role; the stable guidance sentence; escaped provenance (T10). |
| R5 | The parent design's claim was wrong | Corrected here and in the design document. |

## Review

Reviewed read-only by `gpt-6.2-sol` through Codex at high reasoning, before any
code. Verdict: *proceed with changes; the slice is the right size*. Eleven
findings, each dispositioned; the plan above carries the changes.

| # | Finding | Disposition |
|---|---|---|
| 1 | **P1 — The rows include person-only skills**; only the listings filter. | **Accepted.** The loader applies the listing's filter itself; a disabled winner refuses without falling through; T3 on the loader, T7 on boot's rows. |
| 2 | **P1 — An indexed path does not authorize a fresh read.** Links are followed; the path is built from directory entries. | **Accepted.** Roots by source from boot and the active ward host; resolution then containment; a regular file; a bounded read; the indexed hash verified; T4 plants an escaping link and a replaced file. |
| 3 | **P1 — A partial body is an invalid success**, and the percentile claim had no byte measurement. | **Accepted.** Whole or refused at 48 KiB including the header; measured sizes above; `ceil(bytes/3)`; T2 pins exact fit and one byte over. |
| 4 | **P1 — Clearing does not make a fresh load fit**; several loads can land in one round. | **Accepted.** A per-exchange allowance counted before results return, and a headroom refusal from the round's estimate; T6. The proposer's allocation stays in S3. |
| 5 | **P1 — Long results are not refused by hooks**, though the reference says so. | **Accepted, scoped to skill loads** as the reviewer advised; the runner reports whether a hook matched, a runner that cannot say fails closed; T9. The general gap is recorded. |
| 6 | **P1 — Skill instructions need bounded authority.** | **Accepted.** One stable guidance sentence; the tool-result role; escaped provenance; replay stated; T10. |
| 7 | **P2 — Keep the verb behind the facade; document the wire shape; `cat` is already a bounded shell.** | **Accepted.** The plan's claims corrected; one round described; S0's stability already qualified by unchanged tool definitions. |
| 8 | **P2 — `NAME` alone is ambiguous for names with spaces or reserved words.** | **Accepted.** Quoted and `--json` forms documented; help carries an example; T8. |
| 9 | **P2 — The tests could pass without delivering a skill to the model.** | **Accepted.** T10's answer depends on a body-only sentinel in the next request; plants for omitted wiring and omitted output. |
| 10 | **P2 — The scenario needs registration and an isolated fixture.** | **Accepted.** T11 as specified; both binaries. |
| 11 | **P2 — The documentation gate and the API disposition were unstated.** | **Accepted.** "No contract change" stated; docs indexed and checked. |

## Outcome

Built as planned, on the branch `skills/decision`:

- `engines/einohand/skills/load.go` — `skill_load`: eligibility, confinement
  by source root with links resolved, the row's hash verified, whole or
  refused at 48 KiB, `ceil(bytes/3)` for the estimate, the per-exchange
  allowance, the headroom refusal (`WithHeadroom`).
- The verb in the table; the loader on the chat plane with the roots boot
  supplies; the stable guidance sentence (`sysprompt.SkillGuidance`);
  the descriptions name the verb; chat puts the round's headroom on the
  tool's context (`daemon/chat/clearing.go` `toolContext`).
- The review rule for long loads in `execInner`, on the runner's
  `Context["hooks"]` — a runner that says nothing fails closed.
- Conformance `chat.skill-load`, registered, through the daemon binary in
  this slice's run; the product's run is in `task verify`.

Evidence — every guard earned on its plant, the production code restored
byte for byte after each (`/tmp/s1_plants.py`, 13 of 13), and the scenario
failing through the binary with the verb removed, the model answering "no
sentinel reached me":

| Test | Plant it fails on |
|---|---|
| `TestLoadToolReturnsTheBody` | the body dropped from the result |
| `TestLoadToolIsWholeOrRefused` | the ceiling removed |
| `TestLoadToolAdmitsOnlyWhatTheListingsOffer` | a person-only winner admitted |
| `TestLoadToolConfinement` | both containment checks removed; the hash check removed |
| `TestLoadToolUnknownNameSuggests` | an empty success |
| `TestLoadToolAllowance` | the allowance ignored; the headroom ignored |
| `TestQuickChatSkillToolsAdmitBySource` | a ward root supplied wrong |
| `TestSkillLoadVerb` | the verb-table entry removed |
| `TestSkillLoadIsReviewedWhole` | the review rule removed |
| `TestQuickChatLoadsASkill` | the loader mounted without the chat's rows; the result left out of the next request |
| conformance `chat.skill-load` | the verb removed |

One plant taught something worth keeping: confinement has two lines — the
folder's resolved path and the file's — and removing one left the test
passing, as it should. The plant now removes both.

Two expectations of mine were wrong and the code right: without a ward
entered its skills are not among the rows at all, so the refusal is "no skill
by that name"; and the Timeline carries a tool's result by constitution, so
the `skill_load` event holds the body as every tool event holds its output.

Recorded for their own changes, in `PLANS.md`: the hook review limit for
capabilities other than skill loads; the one installed skill over the
ceiling; a chat layout that keeps the whole cache prefix.
