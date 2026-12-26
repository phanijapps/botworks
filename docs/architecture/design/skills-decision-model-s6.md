---
id: docs.architecture.design.skills-decision-model-s6
title: "S6 — goal runs: the load verb, and a leaner roster: plan, review, outcome"
type: design
area: architecture
status: active
summary: A goal run's prompt lists sixteen skill rows with their absolute paths and tells the model to read the file, while its plane has no load verb; S6 gives goal runs the verb and makes the rows lean — plan, review findings, and the outcome.
tags: [skills, research, prompts, rules]
updated: 2026-12-24
---
# S6 — goal runs get the verb, and a leaner roster

The parent design is [the decision model](skills-decision-model.md). This is
S6's plan, its review, and — once built — its outcome.

## A correction to the parent design

The design says a goal run "lists every skill in its system prompt, about 7.2k
tokens every run". Both halves are wrong, and the source says so:

- `registry.Rows` lists **at most sixteen** rows (`RowsMax`), the ward's
  first, then a line naming `karta skill search` for the rest.
- Measured on the installed roster (56 offered): the section is **7,622
  bytes, about 2,540 tokens** — sixteen rows of roughly 450 bytes each: a
  name, a description that runs to a paragraph, and an absolute path.

The 7.2k figure is the whole roster in `karta skill list`, which the model
asks for, not what every run carries.

## What is wrong today

- The first line tells the model to **read a file** when a task matches —
  an absolute path under the home, outside the run's ward, which the run's
  shell may refuse.
- The run's plane has `skill_list` and `skill_search`
  (`withSkillList`, `goal_engine.go`) but **no loader**: `karta skill load`
  is refused as not offered in a goal run, though the verb exists.
- Each row carries that path — useful only to `cat` it.

## The change

### The verb on goal runs

`withSkillList` adds the loader. Its roots are the ones Quick Chat uses —
the home's skills, the shared root while the operator has it enabled, the
run's ward — supplied by boot as one engine dependency,
`SkillRootsFor(sessionID)`. The roots logic moves from boot into the skills
package (`skills.RootsFor`) so both planes share it.

A goal run is one run that may take many steps and delegate; the Quick Chat
allowance of three loads is too tight for it, and per execution it would
multiply across children. So: **one allowance per root run — eight loads and
384 KiB — shared by its children**, put on the root run's context before any
delegation, as Quick Chat puts its three-load allowance on the exchange's.
The loader reads the allowance from the context and falls back to its own
count only where none is carried. The hook review a load gets in Quick Chat
(`execInner`'s rule for `skill_load`) applies in a goal run unchanged.

- A delegated agent with `skills: false` loses the loader with the other
  skill tools (`withoutSkills` strips it too).
- A load is **charged when the tool delivers it**; a headroom refusal, which
  happens before the charge, costs nothing. A hook's later refusal keeps the
  charge: the slot bounded real work.
- Goal runs get the **headroom** Quick Chat gives its tools — the run's
  per-round estimate and the model's input limit on the tool's context —
  and the **authority sentence** in the roster's first line, wherever the
  loader is offered, children included.
- The roots are resolved **at admission**, from the session's active ward
  at that moment, so a ward entered or left mid-run is honoured.

### A leaner roster

In `registry.Rows` — the prompt's section only:

- a row is `- NAME: DESCRIPTION`: **no path**; the verb takes a name.
- the description is capped at **200 runes**, ellipsis included, cut at the
  nearest whitespace or punctuation before the limit and at a rune boundary
  where there is none — a description in an unspaced script keeps its
  beginning rather than vanishing.
- the first line says what to do — load one with `karta skill load NAME`
  when a task matches its description, `karta skill list` to enumerate,
  `karta skill search` to find a match — and says what a loaded skill is:
  procedure for the task, under the run's instructions and the person's
  request, granting no access, tool or consent.

Only the prompt's rows lose the path. `karta skill list`, `karta skill
search`, the ward packet and the load's header keep theirs, and the goal
run's shell guidance says to use the verb where it is offered.

What this is expected to save, to be measured after: the sixteen paths
(about 1.1 KB) and the long tails of the descriptions.

### What S6 does not do

It does not decide which sixteen rows a run carries — the ward's first, then
the user's, as today. That is the proposer's question (S3–S5), and it waits on
the baseline.

## Tests — each fails on its plant

| # | Test | Plant |
|---|---|---|
| T1 | `TestGoalRunPlaneOffersTheLoadVerb` (einohand): `withSkillList` returns a tool named `skill_load`; `karta skill load NAME` through the goal run's command tool returns the body; its limit is eight, not three | the loader left out, or left at the Quick Chat limit |
| T2 | `TestRowsAreLean` (registry): no row carries a path; a long description is capped at a word boundary; the first line names the verb; sixteen rows and the "more" line as before | the path restored; the cap removed |
| T3 | `TestEngineGetsSkillRoots` (boot): the dependency is wired and answers the same roots as the chat plane's verb for a session with a ward entered | the dependency left nil |
| T4 | conformance `research.skill-load`: a goal run's loopback model runs `karta skill load NAME` and answers from a sentinel in the skill alone; the tool row carries the body; the run's request lists no path | the verb unmapped in a goal run |

## Specification delta

A new capability, `goal-run-skills`: a goal run may load a skill by name
under the rules a Quick Chat load follows, with an allowance of eight; the
prompt's roster names skills without paths and points at the verb.

## Risks

| | Risk | Answer |
|---|---|---|
| R1 | A capped description loses the cue | 200 runes; measured after against the installed roster, and the cap is a constant. |
| R2 | A root run and its children need more than eight skills | Eight and 384 KiB shared; a refusal names the limit and tells the model to go on with what it has. |
| R3 | The roster is still the only way a run hears about skills | Said; S3–S5 are that question. |
| R4 | A ward skill in the legacy folder | Both ward skill folders the product reads are authorized under the active ward, each by its own containment check. |

## Review

Reviewed read-only by `gpt-6.2-sol` through Codex at high reasoning, before
any code. Verdict: *proceed with changes; the slice is the right size.*
Thirteen findings, all dispositioned; the plan above carries the changes.

| Finding | Disposition |
|---|---|
| **P1 — Delegated agents could bypass `skills: false`** | **Accepted.** `withoutSkills` strips the loader too. |
| **P1 — Eight loads per execution would multiply across children** | **Accepted.** One allowance per root run on its context, shared by children. |
| **P1 — Goal loads lacked headroom and authority guidance** | **Accepted.** Per-round headroom on the tool's context; the authority sentence in the roster's first line. |
| **P1 — A ward entered mid-run left stale roots** | **Accepted.** Roots resolved at admission from the active view. |
| **P1 — Legacy ward skills were listed but failed confinement** | **Accepted.** Both ward folders authorized, each by its own check. |
| **P2 — The parent overstated coverage and cost** | **Accepted.** Corrected above and in the parent. |
| **P2 — The parser already knows the verb; search returns eight** | **Accepted.** Inventory wiring only; the footer points at list for enumeration. |
| **P2 — Path removal needs consistent instructions** | **Accepted.** Prompt rows only; the goal run's shell guidance names the verb. |
| **P2 — Refusals consumed allowance** | **Accepted.** Charged on delivery; the headroom check precedes the charge. |
| **P2 — Word-boundary truncation erased unspaced text** | **Accepted.** Runes, nearest boundary, rune cut as the fallback. |
| **P2 — T1–T3 left plants undetected** | **Accepted.** Through `RunGoal`, eight then a ninth refused; the byte guard with small limits. |
| **P2 — T4 feasible with a different script** | **Accepted.** A fresh research session; a skill guaranteed a slot; both binaries. |
| **P2 — Moving the roots helper is optional** | **Accepted.** Boot's helper serves all three callers. |

## Outcome

Built as planned on the branch `skills/decision`:

- `withSkillList` adds the loader where roots are known; `SkillRootsFor` is
  an engine dependency boot supplies (`skillRootsDep`), the ward asked at
  admission; `withoutSkills` takes the verb with the rest for `skills: false`.
- One allowance per root run — eight loads, 384 KiB — on the run's context
  before the loop, inherited by children; the loader charges on delivery,
  after the headroom check; goal runs get the per-round headroom on their
  tool context.
- The prompt's roster: `PromptRow` — name and capped description, no path;
  `RowsIntro` names the verb and says what a loaded skill is; the footer
  points at `karta skill list` for the rest. The shell guidance names the
  verb. Both ward skill folders are authorised, each by its own check.
- The conformance scenario `research.skill-load`, registered, through the
  daemon binary.

Measured on the installed roster: the section went from **7,622 bytes
(about 2,540 tokens) to 3,562 bytes (about 1,190)** — a little over half
gone from every goal run's prompt.

Evidence — every guard earned on its plant, the production code restored
byte for byte after each (`/tmp/s6_plants.py`, 10 of 10), and the scenario
failing through the binary with the verb left out of a goal run's plane:

| Test | Plant it fails on |
|---|---|
| `TestGoalRunLoadsSkillsUnderItsOwnAllowance` | the loader left out; left at the Quick Chat limit |
| `TestWithoutSkillsTakesTheVerb` | `skills: false` leaving the verb |
| `TestSkillRows` | the path back in a row; the cap removed; a byte cut for a rune cut |
| `TestRowsNameTheSearch` | the intro without the verb |
| `TestAllowanceByteGuard` | the byte limit removed |
| `TestEngineGetsSkillRoots` | the legacy folder folded into the primary; a ward's skills readable with none entered |
| conformance `research.skill-load` | the verb left out of a goal run's plane |

The race detector earned its keep on the allowance: the first attempt put
it on the context inside `drive`, reassigning the live run's context after the
run had been published — a write the admission path reads. It belongs on the
context before the run exists, in `RunGoal`.

Not tested directly, and said: children drawing on the root run's allowance
— it holds by construction, since a child's context derives from the root
run's, and no test drives a delegated child through nine loads.
