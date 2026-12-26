---
id: docs.architecture.design.skills-decision-model-ux
title: "Skills — the UX that closes the thread: skills in the Log, and two switches"
type: design
area: architecture
status: active
summary: What remains for skills is not machinery. A person is owed two answers — which skills did a turn use, in the Log, and can I turn suggestions off or make them smarter — and two small slices give them; the chat area does not change, and everything else is deliberately not built.
tags: [skills, chat, prompts, providers]
updated: 2026-12-24
---

# Skills — the UX that closes the thread

The thread so far built the machinery. A person picks a skill with `/` and it
loads for certain (S2); the model searches, loads and reads skills through
verbs (S1, S8); tier one offers skills on a task-like message (S3); agent
runs load too (S6); the prompt is cache-stable (S0). The decision model was
measured and left unwired (S5).

What remains is not machinery. A person using the app is owed two answers,
and today it gets neither well:

1. *Which skills did this turn use, and who chose them?* The Log shows
   commands, not acts — `Called bash` — and never shows a picked skill at all.
2. *Can I turn this off, or make it smarter?* No switch exists anywhere.

Two slices answer them. The chat area does not change. The rest of this page
is mostly a list of what is not built.

**Status.** U1 is built — the Log lists a turn's skills, its guards earned on
twenty-one plants, its two conformance scenarios asserting the row through the
real binary, and a browser test opening the Log on a turn with a pick, an
offer and a call. U2 is built too: the card in Settings → Skills, the route,
the ranker over `/v1/systemone`, and its twenty-four plants; the
`skills.suggestions` scenario runs the whole arc through the real daemon with
a stand-in for Ollama. Two things came out different from the page below, as
builds do. The `ModelPicker` cannot be limited to local providers, so the
card offers a plain select of this device's models — and the daemon, not the
card, refuses a model off this device, as `not_local`. The endpoint's real
shape is one call with the message once in `state` and the questions keyed
by name, which is cheaper than the benchmark's (the S5 record said the
message was repeated per question); its first call pays the model's load, so
saving a model warms it in the background. What stays open is recorded in
the change's task list: real-traffic calibration, and images to a multimodal
model.

Before either slice landed, a read-only review (`zbot-reviewer`) found three
P1s, all fixed and each now earned on a plant: the offer remembered after
the row had reached a live session (above); the ranker's client on the
default transport, which follows redirects and honours environment proxies;
and a failed migration that returned without closing the database. Its P2s
were taken too: the card's and the daemon's "on this device" rules now
agree, a missing `enabled` can no longer read as off, a multi-line roster
row can no longer bend an offered name, and a picked send no longer pays
the proposer for an offer it discards. One of its claims did not hold —
Go's transport lowercases a host before its own loopback exemption — so
the proxy pin is asserted on the configuration, not only on behaviour.

And on first use, the operator's own provider answered `not_reachable`.
Every test and the conformance scenario had written an Ollama provider at
its root address; the app writes one as an OpenAI-compatible base, with
`/v1` — `http://localhost:11434/v1` — and the ranker built its endpoints
under that suffix. One rule, `skills.OllamaRoot`, now reads either
spelling, in the ranker and in the probe; the scenario writes the
provider the way the app does, so the oracle sees what an operator sees.

Fixing that would have exposed the next thing, so it was measured before
the fix shipped: with the address right, the card says ready after every
restart — the probe only lists models — while each message fell back,
because the model was not loaded and a send cannot wait for the load.
Hence the three ways a model is loaded, above.

## What exists today

| Surface | Today |
|---|---|
| The chat area | a user bubble, a reply, and a footer with **View log**. A finished turn shows no work steps inline. This plan leaves it exactly as it is |
| The Log (the context panel) | the turn's rows, built from the exchange's messages. A skill command reads `Called bash`, with the raw command in its detail. A picked skill and an offer are Timeline steps in prose; they are not rows, so they never reach the Log |
| A pick with no model call | the model answers from the skill's instructions without a tool call, so the turn has no rows — and no **View log** button. The one certain use of a skill is the one the Log cannot show |
| The composer | `/` picks a skill; a chip shows it; it loads for certain |
| Settings → Skills | one card: whether to use the shared Agent Skills library. Nothing about suggestions |
| Settings → Advanced | Dream schedule, Dream proposals, Distillation, Embeddings, Capability, Knowledge types. Nothing for skills, and none of it belongs there |
| The proposer | tier one, always on, no setting in the UI or in config |

The listing already leaves out person-only and shadowed skills, and the
installed roster holds no person-only skill (0 of 14 managed, 0 of 43
shared) — so there is nothing to hide from the `/` menu.

## U1 — skills in the Log

**The chat area does not change.** Chips under an answer were drawn and set
aside: the operator chose the Log. The Log becomes the one place that says
which skills a turn used. For the mocked turn it lists:

| Row | Icon | Who |
|---|---|---|
| Picked skill archify | person | *by you* |
| Suggested skills company-research | bulb | *not used* |
| Searched skills “release diagram” | book | the model |
| Loaded skill archify | book | the model |
| Read archify/references/recipes.md | book | the model |
| Ran node bin/archify.mjs —in release.json | wrench | the model |

Where each row comes from — and the two are the whole mechanism:

- **The person's row remembers.** The person's message row stores what the
  turn started with: `skills: {picked, offered: [], tier}` — the `/` pick's
  name, the names offered, and which tier offered them. Both are decided
  *before the row is written*: a pick is admitted first (S2a), and an offer
  needs only the message, so the proposer is asked before the row exists and
  its decision is carried to the composer. The row is born complete, which is
  what a live Log needs — the first build remembered the offer *after* the
  row had reached the session, and a review caught that a live turn never
  showed it. One JSON column on `messages`, added by a migration shaped like
  `migrateCachedTokens`; one optional object, `skills`, on `ChatMessage` in
  the contract. Rows are what the Log already reads, so nothing depends on
  replayed events, and the Timeline's own pick and offer steps stay as they
  are.
- **The model's calls are described.** `describeCall` in `chat-stream/steps.ts`
  already names every call's verb and object; it learns the three skill
  verbs, and a skill row takes a book icon where a command keeps the wrench.
  The row's own output confirms the act — `Skill: x` on a load — read the way
  `parseRecallOutcome` reads a recall's output.

Three rules keep the rows honest:

- *not used* appears only when none of the offered skills was loaded; when
  one was, the row lists the names and the load row tells the rest.
- A load the verb refused keeps its error hint; it is never drawn as a load.
- A row written before the column existed carries no `skills`, and shows no
  skill rows.

**View log** appears for a turn that used a skill even when the model made
no call, and its count is the number of rows the Log lists — so a pick with
no call reads `1 step completed`, and the step is the pick.

No new endpoint. No SSE change. No new UI state. Nothing in the chat area.

**Done when** the Log for a turn with a pick, an offer, a search, a load, a
read and a run lists those six rows with their icons; a pick with no model
call shows **View log** and lists the pick; a turn with no skill shows
exactly today's rows; a refused load keeps its error; the `chat.skill-pick`
and `chat.skill-suggest` conformance scenarios assert `skills` on the
person's row through the generated client.

## U2 — skill suggestions: one card, two switches

A **Skill suggestions** card in **Settings → Skills**, below the card that says
where skills come from — the place a person already goes to decide which
skills exist. It is built like its neighbour: each change saves at once, and
there is no Save button.

1. **Suggest skills to the model** — on by default. Off: no offer step and no
   offer text in the turn. `/` and the verbs keep working — the person's
   choice and the model's own search are not suggestions.
2. **Rank suggestions with a local decision model** — off by default. When on,
   the existing `ModelPicker` names the model, and one status line sits under
   it: *Ready*, *Can't reach it — suggestions use the built-in ranker until
   it's running*, *isn't installed*, *no longer served on this device*
   (`not_local`, when a saved model's provider has moved off the box), or,
   before a model is chosen, *Choose a model to rank with*.
   With suggestions off the second row is disabled and the line says what
   still works: the model's own search, and `/` picks.

The section's one line of description gains *and how it suggests them* — a
copy change, proposed with the mockups rather than assumed.

**The contract.** `GET` and `PUT /api/skills/suggestions`, returning
`{enabled, decision_model, decision_model_status}`; the status is read-only,
and each change is one `PUT`. The handler mirrors `dream_settings_handlers.go`.
The setting lives in `~/.zbot/config/skills.json` and is read on each send,
as the dream schedule is, so a change needs no restart.

**The backend half — S5, wired.**

- `skills.Ranker`: one method, given the message and tier one's candidates
  (about eight), returns them ordered. Two implementations: none, which keeps
  tier one's order, and the decision model.
- The client: `POST {base_url}/v1/systemone` with the rubric as a constant
  and the candidates as the questions. A timeout of 1.5 s, or any error,
  falls back to tier one's order. No retries, no queue, no cache. It is the
  only client the ranker, its probe and its warm-up may use, and it is
  pinned to the device twice over: it follows no redirect — a 307 would
  re-post the person's message wherever it points — and takes no proxy from
  the environment (`skills.RankerClient`).
- `chat` composes it as it composes the picker. The proposer keeps its own
  scorer; the ranker only re-orders what tier one found.
- The status is probed when the card loads and when it is saved — never on
  the send path.
- The model is loaded before the first message needs it, three ways: when a
  model is saved; when the daemon starts with one configured; and when a send
  finds it cold — in the background, at most once a minute. The third exists
  because a send gives the ranker its 1.5 s and lets go, and Ollama drops a
  load with the connection that asked for it: measured, a call abandoned at
  1.5 s leaves the model unloaded, and a patient one loads it in 25 s. Ollama
  is also asked to keep the model thirty minutes past its last use, where its
  default is five.
- With the setting off, the person's row carries no `offered`; with the
  decision model on, it carries `tier: 2`, which is how U1's row knows to say
  the decision model offered.

**Done when** the setting off changes nothing, byte for byte, from today's
send without an offer; with the decision model on and reachable, the two
hard-negative messages of S5's labelled set that tier one offers are not
offered; with the model stopped, the send completes in tier one's order;
the card's state survives a restart; the card's five states are each drawn
and tested — default, ready, unreachable, on without a model, off; the card
has a conformance scenario (`skills.suggestions`) and a Playwright case under
its `@scenario:` tag.

**The price, said on the card:** about half a second on a message that gets
suggestions, while the model is loaded — measured on the endpoint at three
questions in 153 ms and twenty in 0.9 s.

## Order and size

| Slice | Builds | Size (an estimate) |
|---|---|---|
| **U1** | one column and its migration, one contract field written at commit; `describeCall`'s three verbs; the person's row as leading Log rows; the View log condition | small: about 60 lines in the daemon and store, about 70 in the UI, unit tests, two scenario assertions |
| **U2** | the card, two routes, the handler, the ranker and its client | medium: a ~120-line handler, a ~150-line card (no save state), a ~150-line ranker, one scenario |

U1 first: it is what a person feels, it adds no route, and U2's tier rides on
its field. When both have landed, the `skills-decision-model` change is
archived.

## What closes, and what stays open

- **S4, pinning** — closed, not built: the offer rides the turn.
- **S7, the other decision sites** — closed, not built: with the person's
  pick and one proposer there is no second site worth a proposer. Reopened
  if one appears.
- **The load band** (loading on a high score, unasked) — not planned. Offers
  first prove they lead to loads; U1's suggested-and-loaded rows are the
  evidence to read.
- **Calibration** — CJK messages get no offers, and the manifest cache is not
  freshness-checked. Engineering follow-ups, recorded in `PLANS.md`; no UI.

## Not built, on purpose

Chips in the chat area — drawn, and set aside for the Log. Per-skill
suggestion weights. Thumbs up and down on offers. A rubric or threshold
editor. Per-chat skill sets. A skill marketplace. Permission prompts for a
skill's scripts — the shell is unsandboxed by design and every call is on the
Log. Hiding person-only skills from `/` — already excluded, and none
installed.

The mockups were drawn for this page on the app's own compiled stylesheet and
tokens, in the Signature theme, light and dark, with fictional content; every
secondary text measures at least 5.7:1. They are not committed.
