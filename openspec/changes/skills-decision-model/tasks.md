---
id: openspec.changes.skills-decision-model.tasks
title: Skills decision model — tasks
type: change
area: openspec
status: active
summary: One section per slice; S0 is detailed, the rest are filled in as each is planned and built.
tags: [openspec, skills, chat, prompts]
updated: 2026-12-23
---
## S0 — a cache-stable prompt for Quick Chat

Plan and review: `docs/architecture/design/skills-decision-model-s0.md`.

- [x] 0.1 `cached_tokens` in `contracts/openapi.yaml` (optional, non-negative), `CONTRACT_CHANGE=1 task codegen`, before any handler
- [x] 0.2 `sysprompt.Renderer.Split`: one validated pass; the volatile input's section out of the head and into the tail (T5)
- [x] 0.3 `RecallBody` escapes tags; the constant heading; the stable guidance sentence (T4)
- [x] 0.4 The composer seam returns `ComposedPrompt{System, Turn}`; the boot wiring uses `Split` (T1)
- [x] 0.5 The turn prefix is applied to the current row's `ModelText()` by ID, never stored; the transcript events exclude it (T1, T2)
- [x] 0.6 `ChatUsage.CachedTokens` with its reported flag — three spellings, completion and stream (T6)
- [x] 0.7 `messages.cached_tokens`: fresh schema, guarded migration, insert, every scanner projection; summed across rounds onto the answer row (T7, T8)
- [x] 0.8 The API view returns the field; conformance scenario `chat.cached-tokens` registered and driving it (T10)
- [x] 0.9 `TestQuickChatKindOneSystemMessage` rewritten; T3 and T9; Quick Chat composition docs updated; `task verify` green

## S1 — loading a skill in Quick Chat

Plan and review: `docs/architecture/design/skills-decision-model-s1.md`.

- [x] 1.1 `skills.NewLoadTool`: eligibility, confinement by source root, hash against the row, whole or refused at 48 KiB, unknown names refused with suggestions
- [x] 1.2 The per-exchange allowance and the headroom refusal
- [x] 1.3 The verb `skill load` in the table; help lists it with an example and omits it unmounted; quoted and `--json` names
- [x] 1.4 The review rule for long loads: refused unless the runner confirms no hook matched
- [x] 1.5 The loader on the chat plane with boot's roots; the stable guidance sentence; the descriptions name the verb
- [x] 1.6 chat puts the round's headroom on the tool's context
- [x] 1.7 Conformance `chat.skill-load`, registered, through both binaries
- [x] 1.8 The parent design corrected; package, product and hooks docs; the general hook gap recorded in PLANS.md; `task verify` green

## S2a — the pick: the contract and the daemon's picked send

Plan and reviews: `docs/architecture/design/skills-decision-model-s2.md`.

- [x] 2a.1 `skill` and `skill_hash` on `ChatSend`; `CONTRACT_CHANGE=1 task codegen` first
- [x] 2a.2 `skills.PreparePick`: the verb's admission, the shown hash, the envelope within 48 KiB
- [x] 2a.3 One allowance per exchange, on the tools' context; the pick draws first
- [x] 2a.4 The picked send: the request built in memory, measured, then committed; the headroom refusal
- [x] 2a.5 `PreparePick` before the headers; the hooks a load runs; 400 `skill_refused` on both endpoints; the terminal frame's error for the headroom
- [x] 2a.6 The turn: the message and the skill between id lines; the standing sentence; the step on the Timeline
- [x] 2a.7 T1–T7, the scenario registered; docs; `task verify`

## S2b — the composer

Plan and review: `docs/architecture/design/skills-decision-model-s2b.md`.

- [x] 2b.1 `content_hash` on the listed skill, from the registry's own record
- [x] 2b.2 The decisions, pure, with the decision table as unit tests
- [x] 2b.3 The chip; the send carrying `skill` and `skill_hash`; the guard before any route
- [x] 2b.4 The snapshot and restore on a refusal; the activation counter; reconcile, never re-post
- [x] 2b.5 Five Playwright cases; the scenario web-covered
- [x] 2b.6 A plant pass over the composer's guards (7 of 7)
- [x] 2b.7 The dropped-stream case with a pick (reconcile once, never re-post), earned on its plant

## S3 — the proposer, tier one

Plan and review: `docs/architecture/design/skills-decision-model-s3.md`.

- [x] 3.1 The scored search (`registry.ScoredSearch`); the proposer's own scorer over content terms
- [x] 3.2 The labelled set, fictional, with hard negatives; the band recomputed from it; recall and the ordinary false-offer rate floored
- [x] 3.3 The offer in the turn after the recall; none on a picked send; the standing sentence; the Timeline step
- [x] 3.4 T1–T5, the scenario registered; the per-send cost measured; docs; `task verify`
- [ ] 3.5 Real-traffic calibration from the Timeline's offers; a freshness-checked cache of parsed manifests if the 48 ms matters; CJK fixtures

## S8 — a skill's other files

Investigation, council memo and outcome: `docs/architecture/design/skills-decision-model-s8.md`.

- [x] 8.1 The investigation of the installed roster; the council (oracle, reviewer; one pass)
- [x] 8.2 The load lists the folder's files; the pick lists them after its block
- [x] 8.3 `karta skill read NAME PATH`: the load's admission, the skill's own folder as the root, text only, whole or refused, refused by name when missing
- [x] 8.4 Bytes charged, six reads a cap; the 4 KiB review rule; `skills: false`; both planes; the standing text
- [x] 8.5 T1–T7, the scenario registered; the spec; docs; `task verify`
- [x] 8.6 Scripts run directly by the shell: the load names the folder and each script's interpreter, and the rule for running from the folder; `chat.skill-run` on the product, through the product's real shell
- [ ] 8.7 Images to a multimodal model; the verb for a ward's skills

## S4 — topic detection and pinning
- [ ] not built by decision: the offer rides the turn (S3), so the head is already stable; revisit if the per-message offer proves noisy or the scan's cost matters

## S5 — the proposer, tier two
- [x] 5.1 Benchmarked against tier one on the labelled set: it wins (recall 1.00; hard negatives 0.33 at 0.4) at ~1 s a send — `docs/architecture/design/skills-decision-model-s5.md`
- [x] 5.2 An opt-in re-ranking slice — built as U2: `skills/rank.go`, the setting, the Timeline step's tier

## S6 — goal runs: the load verb, and a leaner roster

Plan and review: `docs/architecture/design/skills-decision-model-s6.md`.

- [x] 6.1 The loader on goal runs where roots are known; `SkillRootsFor` from boot, the ward asked at admission; both ward folders
- [x] 6.2 `skills: false` takes the verb
- [x] 6.3 One allowance per root run (8 loads, 384 KiB) on its context; charged on delivery; per-round headroom
- [x] 6.4 The lean roster: no path, 200-rune cap, the intro names the verb and says what a loaded skill is; the shell guidance
- [x] 6.5 T1–T4, the scenario registered; the parent corrected; docs; `task verify`

## S7 — the other decision sites
- [x] closed without a build: with the person's pick and one proposer there is no second site worth a proposer; reopened if one appears

## U1 — skills in the Log
Built. The chat area does not change.
- [x] U1.1 Contract first: `ChatMessage.skills`, an optional object on the person's row — `picked`, `offered`, `tier`; one JSON column on `messages` by a migration shaped like `migrateCachedTokens`; written when a send is committed, where the prepared request already holds the pick and the offer; a row older than the column carries none
- [x] U1.2 `describeCall` learns the skill verbs — Searched skills, Loaded skill, Read — with a book icon where a command keeps the wrench; a refused load keeps its error hint
- [x] U1.3 The Log lists the person's row as leading rows: Picked skill x (by you), Suggested skills a, b (not used — only when none was loaded); View log appears for a turn that used a skill with no model call, and its count is the rows the Log lists
- [x] U1.4 Unit tests for the rows, the not-used rule and the refused load; the pick and suggest scenarios assert `skills` on the person's row through the generated client

## U2 — skill suggestions: one card, two switches
Built. Planned in the same page.
- [x] U2.1 Contract first: `GET`/`PUT /api/skills/suggestions` (`enabled`, `decision_model`, read-only `decision_model_status`); the handler; `~/.zbot/config/skills.json`, read on each send
- [x] U2.2 `skills.Ranker` and the decision-model client (`/v1/systemone`, the rubric a constant); a timeout or any error falls back to tier one's order
- [x] U2.3 Offers gated by `enabled`; the offer step's field carries the tier
- [x] U2.4 The card in Settings → Skills, below the shared-skills card, saving at once like its neighbour; one status line; default, ready, unreachable, not installed, choosing, off; the section's description copy. A select of this device's models stands in for the `ModelPicker`, which cannot be limited to local providers — and the daemon refuses a model off this device (`not_local`)
- [x] U2.5 The `skills.suggestions` scenario, every guard earned on its plant; docs; `task verify`
- [ ] Archive this change — the operator's call: 3.5 and 8.7 stay open by decision, and the archive would carry them
