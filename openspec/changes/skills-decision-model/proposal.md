---
id: openspec.changes.skills-decision-model.proposal
title: Skills decision model — proposal
type: change
area: openspec
status: active
summary: Decide per turn which skills an agent is given — load, suggest or ignore — instead of putting the whole roster in the prompt; eight slices, each planned and reviewed before it is built.
tags: [openspec, skills, chat, prompts]
updated: 2026-12-23
---
## Why

Fifty-six skills are indexed, and the full roster costs about 7.2k tokens in every run that carries it. Quick Chat carries none and offers no way to load one: the composer's slash menu types `Use the X skill.` and the model cannot read the skill it is told to use. A goal run pays for all of them whatever the goal needs.

Putting the roster into Quick Chat is not the fix — it would cost more than most conversations. What a turn needs is *some* skills, *some* of the time: a decision, made per turn. The design is `docs/architecture/design/skills-decision-model.md`.

## What Changes

A decision model with three bands — **load** (score ≥ 0.75; the body, at most 3 bodies or about 8k tokens a turn), **suggest** (0.4–0.75; one line), **ignore** — fed by a proposer that proposes and never decides. The agent decides by calling a load tool; a person's explicit pick loads with certainty. Candidates are pinned per topic in a cache-stable head, so the prompt stays cacheable.

Eight slices, built in order, each shippable alone:

- **S0** — a cache-stable prompt for Quick Chat: the recall rides the turn, hardened against forgery; the cache hits the provider reports are recorded.
- **S1** — the skill capability: `skill_search` and `skill_load` on the Quick Chat plane.
- **S2** — the explicit pick loads with certainty.
- **S3** — the proposer, tier one: retrieval, the bands, a labelled set.
- **S4** — topic detection and pinning.
- **S5** — the proposer, tier two: a local model, shipped only if it wins on the labelled set.
- **S6** — agent runs get the capability in place of the full roster.
- **S7** — the other decision sites.

## Capabilities

### New capabilities

- `quick-chat-prompt`: what is stable in Quick Chat's prompt, what rides a turn, and what is recorded (S0).

### Modified capabilities

_None yet._ Later slices add their own deltas here as they are planned.

## Impact

- `daemon/chat` (the composer seam, the request layout, the final-round note, usage accounting) and `daemon/boot/researchpath.go` (the composer wiring)
- `engines/einohand/lib/sysprompt` (`Split`), `lib/providers` (`ChatUsage.CachedTokens`), `lib/store` (the `cached_tokens` column)
- `contracts/openapi.yaml` (`cached_tokens` on a chat message) and the regenerated clients
- Later slices: `engines/einohand/skills`, the Quick Chat tool plane, the composer in `agent-jk/ui`
