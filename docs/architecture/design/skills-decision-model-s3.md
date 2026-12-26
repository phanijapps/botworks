---
id: docs.architecture.design.skills-decision-model-s3
title: "S3 — the proposer, tier one: candidates in the turn, thresholds from a labelled set: plan, review, outcome"
type: design
area: architecture
status: active
summary: The model does not reach for a skill on its own; S3 puts up to three candidates in front of it before the first call — retrieval over name and description, banded by thresholds set on a labelled set — plan, review findings, and the outcome.
tags: [skills, chat, prompts]
updated: 2026-12-24
---
# S3 — the proposer, tier one

The parent design is [the decision model](skills-decision-model.md); the
[baseline](skills-decision-model.md#the-baseline-measured) is why this slice
exists: on six task-like questions the model searched for a skill 0 times. This
is S3's plan, its review, and — once built — its outcome.

## What it builds

**Candidates in the turn, before the first call.** For each Quick Chat message
the daemon scores the chat's skill rows against the message with the search it
already has — `registry`'s weighted term match, name 3, description 2, the
semantic fields 1, times a smoothed IDF — and offers the model up to three
lines in the turn:

```
Skills that may help (load one with `karta skill load NAME`):
- NAME: its description, capped
```

A suggestion costs no tool round and adds no body; the model decides whether
to load, as it always could. Nothing is loaded automatically in this slice.

**Bands from a score.** The proposer has its own scorer, over the message's
content terms — its function words dropped — that at least one offered skill
knows: a skill's score is the share of those terms it matches, a term in its
name counting 3 and one only in its description 2, each weighted by a
smoothed IDF over the offered skills, divided by the best any skill could
score. Words no skill knows count for nothing, so a pasted paragraph does not
drown the two words that matter; a term counts once however often it
repeats. Two rules keep a stray word from becoming an offer: a skill is
offered only if it matches at least two distinct terms, or if every term of
its name appears in the message. A skill is suggested when its score is at
least **SuggestAbove**; the three highest are offered. The search the verb
uses is unchanged — it still ranks as it did.

**No suggestion when nothing matches well**, and none for a person-only or
shadowed skill (the search already excludes them).

## The labelled set

A fictional roster of twenty skills with descriptions, and sixty-six
messages — committed under `engines/einohand/skills/testdata/proposer/`:
thirty-six with a right answer, twenty-four ordinary messages with none, and
six hard negatives that use a skill's vocabulary without asking for it. It is
a regression oracle, not a measurement of the operator's usage: the roster is
invented, and real requests differ. It sets the band and holds three numbers,
asserted in a test so none can move silently:

- **recall\@3** on the messages that have a right answer — a floor;
- the **false-offer rate on the ordinary messages** — a ceiling;
- the false-offer rate on the hard negatives — reported.

`SuggestAbove` is recomputed from the set by one rule — among the thresholds
that keep the set's best recall and its best ordinary rate, meeting both
floors, the highest — and the test holds the constant equal to it.

What the set showed when the band was set: recall\@3 **0.86**, and **no**
false offers on ordinary messages. Every hard negative is offered, at every
threshold — *"regex is overkill here, just split the string"* scores a perfect
1 — because a lexical proposer cannot tell a mention of a thing from a request
for it. An offer is three lines the model is told to ignore when it does not
fit, so that rate is reported, not floored. It would not be acceptable for an
automatic load, which this slice does not build.

What the set cannot show: the rate on real traffic. Calibrating on a
representative roster and a held-out set of real requests is not done; the
Timeline step that names each offer is what makes it possible later.

## What it costs

Measured on the installed roster, read-only: about **48 ms a send** to scan
thirteen manifests and propose — a little over 3 ms a manifest, the parse and
the digest. On the full roster of 56 it would be roughly four times that. The
scan is the verb's own row supplier, run once a send under the send lock. If
it comes to matter, the fix is a freshness-checked cache of parsed manifests
(a stat a file against a read, a parse and a hash); it is not built here.

## What it does not build

Automatic loading (the parent's load band) — until suggestions are shown to
lead the model to load; pinning (S4); the local decision model (S5); other
decision sites (S7). Each waits on what this slice measures in use.

## Tests — each fails on its plant

| # | Test | Plant |
|---|---|---|
| T1 | `TestProposerOffersAtMostThreeAboveTheBand` (skills), first clause: the proposer's scores descend with its order, and a whole-name match scores exactly 1 | the scores sorted apart from the order |
| T2 | `TestProposerOffersAtMostThreeAboveTheBand` (skills): four skills clear the band and three are offered, best first; a two-term skill below it is not; one shared word is not, a whole name is; four shared function words are not matches | the band ignored; the cap removed; the single-word rule removed; the function words counted |
| T3 | `TestProposerLabelledSet` (skills): the band equals what the rule recomputes from the set; recall\@3 and the ordinary false-offer rate meet their floors; the hard-negative rate is logged | the band moved; the function words counted |
| T4 | `TestQuickChatTurnCarriesTheOffer` (chat): recall, then the offer, then the request; nothing of the offer in the head, which carries the standing sentence; the stored row keeps the text; a Timeline step names the offers and not their descriptions; the head is the same bytes with and without; `TestPickedSendCarriesNoOffer` | the offer folded into the head; the offer carried on a picked send |
| T5 | conformance `chat.skill-suggest`: a skill described in invented words, a message using three of them; the offer in the first request's last turn and nowhere else; the stored row; the Timeline step; a message with nothing in common offered nothing | the proposer unwired |

## Risks

| | Risk | Answer |
|---|---|---|
| R1 | A wrong suggestion costs the model's attention | Three lines at most, framed as "may help"; the false-offer rate is asserted on the labelled set. |
| R2 | The set is fiction | Said; the numbers are a floor, not a claim about the operator's requests. |
| R3 | The turn grows on every message | About forty tokens a suggestion; nothing when nothing matches. |

## Review

Reviewed read-only by `gpt-6.2-sol` through Codex at high reasoning, before
any code was finished. Verdict: *proceed with changes; the slice is the right
size*. Thirteen findings, all dispositioned; the plan above carries them.

| Finding | Disposition |
|---|---|
| **P0 — `searchImpl` did not compile.** | The review read a file mid-edit. The scored search it saw was then withdrawn altogether: the proposer scores on its own, and the verb's search is as it was. |
| **P1 — The denominator was neither a maximum nor a relevance measure.** | **Accepted.** The proposer's own scorer: content terms some skill knows, name and description, the strongest field, a single-word rule. The sweep had found the same: the first normaliser could not reach recall 0.80 and a tenth together. |
| **P1 — The standing guidance mistook an offer for the request.** | **Accepted.** One sentence, always in the head: an offer is untrusted reference data. |
| **P1 — A pick already supplies the procedure.** | **Accepted.** No offer on a picked send. |
| **P1 — The roster's cost was unmeasured.** | **Measured.** 48 ms a send at 13 rows; the cache that would fix it is named, not built. |
| **P1 — Search eligibility does not establish loadability.** | **Accepted by statement.** An offer is an offer to load, and the load's own admission still decides; hooks stay at load time. |
| **P1 — The calibration set cannot establish the rate.** | **Accepted.** Fiction is a regression oracle; real-traffic calibration is not done, and said so; the Timeline step is what makes it possible. |
| **P1 — T3 rewarded regressions.** | **Accepted.** Floors, not floors-or-better; the band recomputed from the set and held equal. |
| **P2 — CJK prose produces no usable match.** | **Not done; recorded.** The search treats an unsegmented run as one term, so a CJK message is offered nothing — silent, not wrong. |
| **P2 — The offer needs a Timeline record.** | **Accepted.** A step per offer, names only. |
| **P2 — T1, T2 and T4 needed discriminating fixtures.** | **Accepted, and it showed.** The cap plant first passed: the fixture's fourth skill landed nine thousandths under the band. |
| **P2 — T5 underspecified.** | **Accepted.** A description in invented words; the last turn, not the first. |
| **P2 — The parent gave S3 conflicting responsibilities.** | **Accepted.** One threshold; automatic loading deferred. |

## Outcome

Built as planned on the branch `skills/decision`:

- `registry.Terms` — the search's tokenisation, for the proposer. The search's own ranking is unchanged; a scored variant was built first and removed as dead when the proposer took its own scorer.
- `skills/propose.go` — the scorer, `Propose`, `OfferBlock`, `SuggestAbove`
  set from the labelled set under `skills/testdata/proposer/`.
- `chat.ComposedPrompt.Offer`; the ordinary turn is recall, offer, request;
  a picked send carries none; `emitOfferStep` names the offers on the
  Timeline; boot's composer proposes over the chat's rows; the standing
  sentence.
- The conformance scenario `chat.skill-suggest`, registered.

Evidence — every guard earned on its plant, the production code restored
byte for byte after each (`/tmp/s3_plants.py`, 8 of 8, and the scenario
failing with the proposer unwired):

| Test | Plant it fails on |
|---|---|
| `TestProposerOffersAtMostThreeAboveTheBand` | the scores sorted apart from the order; the band ignored; the cap removed; the single-word rule removed; the function words counted |
| `TestProposerLabelledSet` | the band moved; the function words counted |
| `TestQuickChatTurnCarriesTheOffer` | the offer folded into the head |
| `TestPickedSendCarriesNoOffer` | the offer carried on a picked send |
| conformance `chat.skill-suggest` | the proposer unwired |

The plants taught twice. The cap's plant passed because the fixture's fourth
skill scored 0.3128 against a band of 0.3164 — three thousandths — so the
fixture was rebuilt to clear the band by a stated margin and to check that it
does. And a fixture meant to share only function words shared a content word,
"give", and was rightly offered: the proposer was correct and the test wrong.
