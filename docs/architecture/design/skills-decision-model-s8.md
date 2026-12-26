---
id: docs.architecture.design.skills-decision-model-s8
title: "S8 — a skill's other files: listed on load, read through a verb: investigation, council memo, outcome"
type: design
area: architecture
status: active
summary: A skill could point at a reference, a template or an example and the model could not follow it; S8 lists the folder's files in the load's header and adds `karta skill read NAME PATH`, admitted like the load — the investigation, a two-advisor council's memo, and the outcome.
tags: [skills, chat, research, security]
updated: 2026-12-24
---
# S8 — a skill's other files

The parent design is [the decision model](skills-decision-model.md). This is
the investigation, the council's memo, and the outcome. The question was put
to a council at the operator's request; the council is the review of record
for this slice.

## The gap

The Agent Skills format lets a skill folder hold more than its `SKILL.md` —
references, templates, examples, assets, scripts — pointed at by paths
relative to the folder, and the specification says the agent resolves them.
Ours resolved nothing: the load returned the `SKILL.md` and its path, and
stopped there.

**Investigation** (the installed roster, read-only, aggregates):

| | |
|---|---|
| skills that carry files beside `SKILL.md` | 42 of 56 |
| files, total | about 1,590, about 60 MB; 65 over 100 KB, mostly images |
| mentions in `SKILL.md` bodies — a file to **read** | about 204 |
| mentions — a script to **run** | 48 |
| where the files sit | the conventional folders (`scripts/`, `references/`, `assets/`, `examples/`) hold only part; the rest in `docs/`, `tests/`, `evals/`, `renderers/` and the like |

The ward `read` tool refuses paths outside the ward, so it cannot reach a
user's or a shared skill's folder. The shell can — it is recorded as
unsandboxed — but it middle-truncates a result at 50 KB, so a large reference
arrives as a part of a file, which is the invalid success S1 refused; it
dumps binaries; and it records a shell command, not a skill's file being
read.

## The design

**The load lists the folder.** At load time the skill's folder is walked
once — regular files only, links never followed or listed, hidden entries
and `node_modules` skipped, the walk bounded at 400 entries — and the header
gains `Files beside it: references/notes.md (4 KB) · assets/logo.png (18 KB,
binary) · and 37 more`, capped at 64 files and about 2 KiB of text, text
before binary. Then: *paths in this skill are relative to its folder; read
one with `karta skill read NAME PATH`.* The registry keeps no inventory: the
rows are rescanned on every call, and there is no hash to verify a bundled
file against.

**`karta skill read NAME PATH` reads one file.** The load's own admission
runs first — the name, eligibility, source root and the `SKILL.md`'s hash —
so a person-only, shadowed or changed skill is refused exactly as a load
refuses it. Then the file, under a **tighter root than the load's**: the
skill's own folder, so a path cannot reach a sibling skill. Links resolved, a
regular file, text only (valid UTF-8, no NUL; a binary is refused with its
size), whole or refused at the load's 48 KiB. A missing file is refused **by
name**, with the folder's real contents and the sentence *you have not read
it; do not proceed as if you had* — the published silent-failure mode of
other harnesses. Reads charge bytes against the exchange's or the run's
allowance, with a cap of six of their own; the headroom applies; the 4 KiB
hook-review rule covers them; `skills: false` strips the verb. The verb takes
two words, or `--json {"name","path"}`.

**A picked skill** names its files after its id-bound block — outside it,
counted in the pick's ceiling, inside the envelope the hooks review.

**Standing text** names the verb once, in the system message's skill
sentence, the roster's first line and the shell's guidance; results ride the
turn, so the head is constant bytes again after one edit.

**Scripts run directly, by the shell — the load hands over the invocation.**
The operator's observation settled this: Archify's script had run in another
harness without any verb, because that harness told the agent where the skill
lived. What was missing here was not a capability but the direct invocation.
On the installed roster about 420 files are scripts, **3 of them executable by
mode**, 456 without a shebang — so "run the script" hides a decision every
time: which interpreter, and from which directory. The load makes it for the
model: the header names the **folder** outright (`Folder: ~/.zbot/skills/x/`),
every script in the listing is tagged with the command that runs it — the
shebang's program first, then the extension (`run: python3`, `run: node`,
`run: bash`), `executable` when the file is runnable by mode — and the rule
line says how: *run a script from the folder — `cd <folder> && <interpreter>
<path> ARGS`* — so relative paths inside the script resolve. Running a bundled
script through a capability remains unbuilt and unneeded: the shell is
recorded as unsandboxed, and the Timeline already records each shell call.

Where the shell exists. The plain-shell capability is the **product's**
(the ward shell): on the headless daemon only `karta` verbs are offered, and a
script cannot run there. The conformance scenario for scripts is
product-only for that reason.

## Council memo

- **Question:** how the capability gives an agent a skill's bundled files
  without weakening the load's admission. Scope: the load and the pick, the
  registry's skill record, the prompt text, both planes. Non-goals: authoring
  skills; the proposer.
- **Roster:** fallback mode — no `council-*` profiles exist. `oracle`
  (forked context; run `38207dd8-bb06-4549-9706-0ea297168b8b`) and `reviewer`
  (its normal fresh context; run `7c6ff9a1-fcc5-403c-89d8-fe7f0c270e6b`), both
  read-only, on this worktree. One pass; pass cap two.
- **Recommendation, both, independently:** the listing plus the read verb —
  design A. Confidence: oracle high, reviewer medium — the code paths are
  verified; the caps and the listing's cost are estimates.
- **Agreed (seven):** the design; scripts out of the slice; the listing walked
  at load time rather than inventoried in the registry; reads charged in
  bytes with a cap of their own, not the three-load count; the 4 KiB review
  rule extended to reads and `skills: false` stripping the verb; text only,
  binaries refused with their size; a missing file refused by name with the
  sentence.
- **Disputed (one, minor):** flagging references in a skill's prose that do
  not exist. The reviewer proposed it; the oracle warned of false alarms
  from prose. **Left out:** the by-name refusal on read keeps the safety
  without the noise. No cross-exam was needed — nothing disputed affects the
  recommendation.
- **Rejected alternatives, with the council's reasons.** Auto-bundling pays
  tokens on every load for a minority of skills, guesses paths from prose,
  pushes skills past the ceilings, and is refused by the review rule whenever
  a hook matches; an opt-in frontmatter key can inline selectively once the
  verb shows how often reads happen. Leaving it to the shell is the state
  described above. Widening the ward `read` tool fails Quick Chat outright
  without an entered ward, and moves skill admission into the product's ward
  tool.
- **The operator's question — "as simple as naming the location?" — settled
  as:** the listing is the progressive-loading mechanism, and it is as simple
  as it looks; what the council adds is *how a file is read*, because the
  shell's truncation, its binaries and its silence on the Timeline are real
  defects, and the verb is small: the admission, the bounded read and the
  verb machinery already existed.
- **Owner decisions:** whether running bundled scripts through a capability is
  ever wanted — a separate, opt-in slice; whether images should one day be
  served to a multimodal model; the caps (64 files listed, 2 KiB of listing,
  six reads).
- **What would change the decision:** a measurement that most loads are
  followed by one small read would make a selective auto-inline the better
  default; a finding that operators commonly run a matching Post-Tool-Use hook
  would make the 4 KiB rule refuse nearly every read, and want a
  reviewed-by-hash alternative.

## Tests — each fails on its plant

| # | Test | Plant |
|---|---|---|
| T1 | `TestFilesListsWhatSitsBesideTheSkill` (skills): regular files beside the skill, text before binary, links and hidden entries never, sizes and kinds; a folder of ninety files capped and counted, its text bounded | hidden entries listed; the cap removed |
| T2 | `TestReadResourceAdmitsLikeTheLoad` (skills): a file whole under its header; a person-only skill refused as a load refuses it; a missing file refused by name with the folder and the sentence; a sibling skill out of reach; an absolute path refused; binary and oversized refused whole; the seventh read refused; bytes in the same budget; headroom | the root widened to the source root; the binary check removed; the sentence removed; the cap removed; the charge removed |
| T3 | `TestSkillReadVerb` (einohand): two words and `--json`; arity; the help; unmounted is not offered; a long read with a matching hook refused whole; `TestWithoutSkillsTakesTheVerb` | the verb-table entry removed; the review rule not extended; `skills: false` leaving the verb |
| T4 | `TestGoalRunReadsASkillsFile` (einohand): a goal run reads a file through the verb | the reader left out of the goal plane |
| T5 | `TestPickedSkillListsItsFilesAfterItsBlock` (chat): the listing after the id-bound block, never inside, the file's text never in it, the ceiling counting it | the listing removed from the pick |
| T6 | `TestPlanesOfferTheReadVerb` (boot): the chat plane mounts list, search, load, read, and the read cannot leave the skill's folder | the reader left out of the chat plane |
| T7 | conformance `chat.skill-read`: the load's row lists the file; the model reads it through the verb, whole, and answers from the file alone; a missing file refused by name with the folder's real contents | the verb unmapped |
| T8 | `TestFilesListsWhatSitsBesideTheSkill`, the interpreter clauses: a shebang outranks the extension; an executable by mode is tagged `executable`; a file with no rule is no script; a binary never is. The load names the folder; a picked skill names it with its files | no interpreter named; the shebang ignored; the folder line removed from the load and from the pick |
| T9 | conformance `chat.skill-run` (product only): a script not executable by mode, tagged `run: bash`; the product's real shell runs it from its folder by the header's invocation; the model answers from the script's output alone | — (the header's assertions are planted through T8) |

## Outcome

Built as designed on the branch `skills/decision`:

- `skills/resources.go` — `Files`, `FileLine`, `NewReadTool`,
  `ReadResource`, `Allowance.ChargeRead`; `ReadName`.
- The load's header names the files (`filesLine` in `load.go`); the pick's
  block lists them after its id-bound block (`pick.go`).
- The verb in the table (`twoPositional`), the review rule extended,
  `skills: false` strips it, both planes mount it (`quickChatSkillTools`,
  `withSkillList`); the standing text in `SkillGuidance`, `RowsIntro`, the
  shell's guidance and the chat command tool's description.
- The conformance scenario `chat.skill-read`, registered.

Evidence — every guard earned on its plant, the production code restored
byte for byte after each (`/tmp/s8b_plants.py`, 17 of 17), the read scenario
failing through the binary with the verb unmapped, and the run scenario
passing on the product through the product's real shell.

One plant could not be earned and taught why: the listing's symlink branch
was dead logic — a directory walk never follows a link, and a link's own
entry is never a regular file — so the branch was removed rather than left
as an untestable claim. And the run scenario, tried on the daemon first,
showed what the code had not said: the headless daemon offers no shell, so a
skill's script can run only on the product.

## Specification delta

`quick-chat-skills` gains: **a load lists the files beside the skill**, and
**a file is read through `karta skill read NAME PATH`**, admitted like the
load, confined to the skill's folder, text only, whole or refused, refused
by name when missing.

## Not done

Running bundled scripts through a capability — not built, and by this slice's
evidence not needed: the shell runs them directly when the load names the
command. Serving images to a multimodal model. Flagging broken references
found in prose. The verb for a ward's skills is untested — a ward skill's
folder is inside the ward, where the ward `read` tool already reaches.
