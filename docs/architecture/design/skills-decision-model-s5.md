---
id: docs.architecture.design.skills-decision-model-s5
title: "S5 — the decision model, benchmarked: the evidence, and the decision it leaves"
type: design
area: architecture
status: active
summary: The local decision model was run against tier one on the labelled set — it reads every hard negative better and loses nothing on recall, at about a second a send; the numbers, and what would have to be true to ship it.
tags: [skills, chat, prompts, providers]
updated: 2026-12-24
---
# S5 — the decision model, benchmarked

The parent design said the local decision model ships only if it beats
tier one on the labelled set ([S3](skills-decision-model-s3.md)). This is that
measurement, and the decision it leaves. Nothing is wired into the daemon.

## The benchmark

The [labelled set](skills-decision-model-s3.md#the-labelled-set) — twenty
fictional skills, sixty-six messages: thirty-six with a right answer,
twenty-four ordinary messages with none, six hard negatives. For each message
one batched call to the local model (`nemotron-3.5-decision` through Ollama's
`/v1/systemone`), twenty questions — one a skill — each a three-level rubric
("not at all / somewhat / directly") on whether the message asks for what the
skill does; the answer's expected level, over two, is the score. Local only;
nothing left the machine. The script is not kept: it is two screens, and the
numbers below are the record.

| | recall\@3 | false offers — ordinary | false offers — hard negatives |
|---|---|---|---|
| tier one, S3 (lexical) | 0.861 | 0.000 | 1.000 |
| decision model, threshold 0.2 | 1.000 | 0.000 | 0.500 |
| decision model, threshold 0.4 | **1.000** | 0.000 | **0.333** |
| decision model, threshold 0.6 | 0.972 | 0.000 | 0.167 |
| decision model, threshold 0.9 | 0.861 | 0.000 | 0.167 |

What it costs: about **1.0 s a call** warm (median 1.02 s over sixty-five calls),
about **3,363 input tokens** — each question repeats the message — and the
first call after the daemon starts pays the model's load (5.7 s here, from
warm; about 40 s cold, measured earlier).

## What it says

- **It wins on the set.** Every point of recall, and two of every three hard
  negatives that the lexical proposer offers, it does not: it reads *"regex
  is overkill here"* as the non-request it is. By the parent's own rule, that
  is the case for shipping it.
- **The evidence is thin.** Six hard negatives; 0.333 is two of six, and the
  set is fiction. The win is real on this set and unmeasured on anyone's
  requests.
- **The price is a second on every send**, before the model's first token, on
  a machine that may be busy; and a dependency on a local model being
  installed and loaded — on a machine without it, the proposer must fall back
  to tier one.

## The decision it leaves

S5 is **not wired**. To ship it, a slice would need: an engine-side client for
`/v1/systemone` over the loopback Ollama; the rubric as a constant; tier one
as the first cut — the decision model re-ranks the, say, eight candidates
retrieval finds, not all fifty-six, which keeps a call near 0.4 s (the
[earlier measurement](skills-decision-model.md#the-decision-models-endpoint-measured));
a timeout that falls back to tier one's order; a setting, off until the
operator turns it on; and the Timeline step saying which tier offered. Until
then tier one offers, and the Timeline's offers are what a real-traffic
calibration would read.

## Outcome

Measured; not built. Recommended as the next slice, opt-in, with the
re-ranking design above.
