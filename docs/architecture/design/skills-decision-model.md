---
id: docs.architecture.design.skills-decision-model
title: Skills — a decision model for what an agent is given
type: design
area: architecture
status: active
summary: Which skills a turn is given, decided per turn rather than by putting the whole roster in the prompt — the bands, the proposer, and the eight slices that build it, each planned, reviewed, then implemented.
tags: [skills, chat, prompts, providers, product]
updated: 2026-12-23
---
# Skills: a decision model for what an agent is given

Status: in progress — slice S0 is being built; the rest follow in order. Each
slice has a plan of its own under `design/` (`skills-decision-model-s<N>-…`),
reviewed before it is implemented; the OpenSpec change
`skills-decision-model` carries the proposal, the spec deltas and the tasks.

## The problem, measured

Fifty-six skills are indexed at boot (`~/.zbot/data/indexes/skills.json`).

| What | Tokens |
|---|---|
| the full roster in a prompt | ≈ 7.2k, every run |
| a skill body — median | ≈ 2.2k |
| a skill body — 90th percentile | ≈ 5.5k |
| a skill body — largest | ≈ 15k |

Two failures follow from those numbers.

**Quick Chat can find a skill and cannot load one.** The exchange offers the
model one tool — the command tool — behind which `karta skill list` and
`karta skill search` already name the skills; what it lacks is a way to read
one, other than a shell command for a path a ward may refuse. The composer's
slash menu does not load anything either: it types `Use the X skill.` into the
message. (S1 corrects an earlier version of this paragraph, which said the
exchange offered no skill capability at all, and adds the verb.)

**A goal run pays for all of them.** The research kind lists every skill in
its system prompt, whatever the goal needs.

Putting the roster into Quick Chat would cost more than most conversations,
so the fix is not "add the roster". A turn needs *some* of the skills, some of
the time — which is a decision, made per turn.

## The decision model

For each turn, each skill falls in one of three bands.

| Band | Score | What the turn gets | Budget |
|---|---|---|---|
| **load** | ≥ 0.75 | the skill's body, in the context | at most 3 bodies, about 8k tokens a turn |
| **suggest** | 0.4 – 0.75 | one line naming the skill and what it is for | at most 3 lines |
| ignore | below 0.4 | nothing | — |

The score comes from a **proposer**, and the proposer proposes — it is never
the authority:

- In an agent run, the agent decides. The proposer's candidates are offered;
  the agent loads a skill by calling the load tool.
- An **explicit pick** — the person choosing a skill — loads with certainty.
  No score intervenes.
- A budget caps every turn whatever the scores say.

The thresholds above are starting values, to be set from the labelled set
(S3) and the benchmark (S5), not assumed.

**The proposer comes in tiers.** Tier one is retrieval — the message against
each skill's name and description — with no model in the loop. Tier two is a
small local model, shipped only if it beats tier one on the labelled set.

**Candidates are pinned, per topic.** A turn's candidates change with every
message; a list that changes with every message cannot sit in a cacheable
prompt. So the session's *topic* is detected, the topic's candidates are
pinned into the stable head of the prompt, and they are re-pinned only when
the topic changes. That requires a prompt whose head is stable to begin with —
which Quick Chat does not have today, and which is why S0 comes first.

## The slices

Built in order; each is shippable alone.

| Slice | What it builds | Done when |
|---|---|---|
| **S0 — a cache-stable prompt** | Quick Chat's system message is the same bytes on every send; the per-message recall rides the turn, not the head; the cache hits the provider reports are recorded | two sends in one session share a byte-identical prefix; the answer row carries `cached_tokens` |
| **S1 — loading a skill** | `karta skill load NAME` behind the command tool — admitted by eligibility, confinement and hash; whole or refused; bounded per exchange and by headroom; reviewed whole | the model can load a skill it found in a Quick Chat exchange, and the Timeline names the load |
| **S2 — the explicit pick** | choosing a skill in the composer loads it for that message | the pick loads with certainty, with no model decision |
| **S3 — the proposer, tier one** | built: candidates in the turn before the first call — at most three, banded by a threshold set from a fictional labelled set (recall\@3 0.86; every hard negative is offered) | the model is offered a skill it was not reaching for; nothing is loaded automatically |
| **S4 — topic and pinning** | not built: its premise was pinning into the head for cache stability, and S3's offer rides the turn with the head unchanged | revisit if the per-message offer proves noisy or the 48 ms scan matters |
| **S5 — the proposer, tier two** | [benchmarked](skills-decision-model-s5.md): it wins on the labelled set — recall 1.00 against 0.86, and it reads the hard negatives — at about 1 s a send; not wired | an opt-in re-ranking slice is the recommendation |
| **S6 — agent runs** | built: goal runs have the load verb, one allowance per run shared with its children, and a leaner roster (about 1,190 tokens, from 2,540) | a goal run loads a skill by name; its prompt's rows carry no paths |
| **S7 — the other decision sites** | not started; waits on S5 — there is no second site to convert until a proposer is worth having | — |

Dependencies: S1 needs nothing from S0 but benefits from it; S3 needs S1 (a
suggestion must be loadable); S4 needs S0 and S3; S5 needs S3's labelled set;
S6 needs S1 and S3; S7 needs S3.

**S8 — a skill's other files** was added when the operator asked how a
template a skill refers to gets loaded. A load now lists the folder's files
and `karta skill read NAME PATH` reads one, admitted like the load
([S8](skills-decision-model-s8.md)).

**The closing UX** is planned in [skills-decision-model-ux.md](skills-decision-model-ux.md):
what remains is not machinery but two answers a person is owed — *which
skills did it use, and who chose them* (U1, rows in the Log; the chat area
does not change) and *can I turn this off, or make it smarter* (U2, one card
with two switches, the decision model wired at last and off until turned
on). When both have landed this change archives; S4 and S7 are closed
without a build.

**Order in practice.** S3 is taken before S2: S2 is composer work in the UI,
which another session is refining at the same time; S3 is engine and boot
only, and depends on nothing in S2.

## The decision model's endpoint, measured

The local decision model is reached through Ollama's `/v1/systemone`, which
takes a **batch of named questions in one call** (1–64). A question is
`{"type": "score", "instructions": "…", "criteria": ["level 0…", "level 1…",
"level 2…"]}` — a rubric of 2–10 levels; the answer is a probability over
the levels, an expected score and a confidence. `choice` and `noul` are the
other two types. Verified on Ollama 0.40.25 with
`nemotron-3.5-decision:latest`, which answers a three-question rubric
correctly and sharply (the matching skill at 0.998 for "directly", the others
near zero).

What a call costs, warm, on this machine — each question repeats the message
in its instructions, so the input grows with questions × message length:

| Questions in the call | Latency | Input tokens |
|---|---|---|
| 3 | 153 ms | 504 |
| 20 | 917 ms | 3,370 |
| 56 — the whole roster | 2.5 s | 9,454 |

So the model is not the proposer. It is the **re-ranker of a retrieval
shortlist** — about 0.4 s for eight candidates — and it is asked **when the
session's topic changes, not on every send**: its answers are pinned with the
candidates (S4), and a turn pays nothing for them. The first call after the
daemon starts also pays the model's load (about 40 s for 8.9 GB), which must
not sit on a send. S5's plan is built on these numbers.

## The baseline, measured

Before building a proposer, the question the whole design rests on: does the
model find and load a skill on its own, now that it can (S1)? Six short,
task-like questions through Quick Chat — a button label to rewrite, a Svelte 5
question, how to add an endpoint, a sentence to shorten, an accessible dialog,
design principles — on the operator's provider, in the default session, each
matching the description of at least one installed skill:

| | |
|---|---|
| searched for a skill on its own | **0 of 6** |
| loaded one | **0 of 6** |
| used any tool round | 1 of 6 (shell, to look at the repository) |
| time to answer, under 80 words | 10–22 s, on a prompt of about 30k tokens |

The tool description tells the model to search. It doesn't. So the agentic
path alone leaves the person's skills unused, and a tool round is not the fix
— it would add to answers that already take that long. What the measurement
supports is offering a candidate **before the first call**, where it costs
nothing: S3's suggestions and, at a high enough score, a loaded body. It
gives no reason yet for the local decision model (S5): whether a learned
scorer beats retrieval is unmeasured, and cannot be until S3 exists to
compare against. S4 and S7 wait on S3 the same way.

## How each slice is done

Plan → review → fix the plan → implement.

1. The plan is written to `docs/architecture/design/skills-decision-model-s<N>-<name>.md`
   before any code: the change, the tests that must fail on their plant, the
   spec delta, the risks.
2. The plan is reviewed read-only by a second model (`gpt-6.2-sol`, through
   Codex), against the constitution and the code.
3. Every finding is fixed in the plan or answered in it, with the reason.
4. Only then is it implemented, verified, and committed — the slice's document
   records the outcome and the evidence.

## Not in scope

Storing, editing or authoring skills (the skill hub's job); the ward's own
skills, which the ward plane already reads; shared Agent Skills, which the
registry already discovers. This design decides what a *turn* is given.
