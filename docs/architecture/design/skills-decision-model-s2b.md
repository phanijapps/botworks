---
id: docs.architecture.design.skills-decision-model-s2b
title: "S2b — the composer: a picked skill is a chip, sent with its hash: plan, review, outcome"
type: design
area: architecture
status: active
summary: The composer's half of the pick — choosing a skill sets a chip instead of typing a sentence, the send carries the skill and the hash the menu showed, a refusal gives the draft back — plan, review findings, and the outcome.
tags: [skills, chat, frontend, contract]
updated: 2026-12-24
---
# S2b — the composer's half of the pick

The daemon's half is [S2a](skills-decision-model-s2.md): a send carrying
`skill` and `skill_hash` loads the skill with the message, or is refused
with 400 `skill_refused` before anything is stored. This slice makes the
composer send it.

## What is wrong today

`pickCommand` in `Chat.svelte` (359–368) writes `Use the <name> skill. ` into
the draft, in Quick Chat as in an agent chat. Nothing is sent to the daemon.

## The change

### The menu carries a hash

`GET /api/skills` gains `content_hash` on each skill: the SHA-256 of its
`SKILL.md`, the same bytes the chat's row indexes — computed by the handler
from the skill's directory, absent when the file cannot be read. The menu
sends it as `skill_hash`, so a substitution between what the person saw and
what the chat resolves is a refusal, never a silent swap.

### The pick is a chip

- In Quick Chat, choosing a skill in the `/` menu sets the composer's
  **picked skill** and leaves the rest of the draft as typed: only the slash
  query that opened the menu is consumed; prose typed around it stays
  exactly. Choosing again replaces it.
- The chip, `Skill: NAME`, sits in the composer bar with a remove control —
  a named `type="button"` in the one button system. Selecting, replacing and
  removing are announced in the composer's live region; focus returns to the
  textarea after each.
- In an agent chat, or on a draft that is a leading `$agent` command, the
  menu keeps typing its sentence: that send starts a goal run, where the
  sentence is what the run reads.
- The pick clears when the active session changes, and when a send is
  committed.

### The send

- The plain send carries `skill` and `skill_hash` through the hand-written
  client wrappers (`sendChatMessage`, `streamChatMessage`), which take them
  as an optional last argument.
- Before sending, the draft, the pick, the session and an edit counter are
  snapshotted. **On `skill_refused`** the pick and the draft come back
  unless the person has typed since — newer edits are never overwritten —
  and the reason is shown as any send error is.
- **The pick rides a plain Quick Chat message only.** With files staged, an
  update to a running exchange, or a research session, a picked draft is
  not sent: the composer says the picked skill rides a plain Quick Chat
  message and asks for it to be removed. Nothing is discarded silently.
- A stream that throws with a pick on it goes through the existing recovery
  path, which reconciles the transcript first — never a blind retry as a
  synchronous POST, which could store the message twice.

### Where the logic lives

The decision — what a pick does with a given draft, whether a picked draft
may be sent — is a pure function in `features/chat-stream/composer-pick.ts`,
unit-tested; the component calls it. The chip is its own component in the
same feature.

## Tests — each fails on its plant

| # | Test | Plant |
|---|---|---|
| T1 | `composer-pick.test.ts`: a pick consumes only the query; a `$agent` draft types the sentence; a picked draft with files, an update run or a research session is not sendable, with the reason | a branch inverted |
| T2 | `TestListSkillsCarriesTheContentHash` (server): the hash is the file's; absent when unreadable | a constant hash |
| T3 | Playwright `@scenario:chat.skill-pick`: `/` → pick → the chip, the draft's prose intact, the removal announced and focus restored; send → the request carries `skill` and `skill_hash`; a mocked 400 → the reason shown, chip and draft kept, a newer edit kept over the old draft; a staged file → the notice, nothing sent; an agent chat still types the sentence; a session switch clears the chip | the chip not rendered; `skill` not sent; the state cleared on refusal |
| T4 | conformance `chat.skill-pick` turns to web coverage | — |

## Risks

| | Risk | Answer |
|---|---|---|
| R1 | The person picks a skill the chat cannot resolve | The hash makes it a refusal with a reason; the draft stays. |
| R2 | A late completion lands after a session switch | The pick is cleared on the switch; a late result for another session is already ignored. |
| R3 | A long component grows | The decisions live in one pure module; the component calls it. |

## Review

Reviewed read-only by `gpt-6.2-sol` through Codex at high reasoning, before
any code. Verdict: *proceed with changes; the slice is the right size*. Ten
findings, all dispositioned; the plan above carries the changes.

| Finding | Disposition |
|---|---|
| **P1 — Streamed refusals were missed.** The wrappers resolve a 400 as `ok:false`; a headroom refusal arrives in the terminal frame's `error.code`, which the mapper dropped. | **Accepted.** `skill_refused` survives both paths (`exchangeErrorCode`). |
| **P1 — Restore before reconciliation; protect newer edits.** | **Accepted.** A keystroke counter; the snapshot taken before the draft is cleared; the restore only when nothing was touched; the provisional empty draft is never autosaved. |
| **P1 — Late results reach the next chat.** | **Accepted.** An activation counter, advanced on every switch; the pick cleared on each. |
| **P1 — Reconciliation alone cannot prevent duplicates.** | **Accepted.** A picked stream that throws reconciles once and is never re-posted; the message says delivery is uncertain. |
| **P1 — The hash can describe different bytes from the menu.** | **Accepted, against my first draft.** The digest lives on the registry's record, from the bytes it parsed; the handler reads nothing. |
| **P1 — A missing hash defeats the guarantee.** | **Accepted.** A skill without a hash cannot be picked in Quick Chat; the reason says so. |
| **P1 — The decision table.** | **Accepted as the tests.** |
| **P2 — The slash rule.** | **Accepted.** Leading whitespace kept; the Skill button removes nothing. |
| **P2 — The Playwright coverage.** | **Accepted.** Five cases; the scenario is web-covered. A dropped stream with a pick is not among them. |
| **P2 — A cited review lacked its line numbers.** | **Accepted.** The S2a record now points at the code. |

## Outcome

Built as planned on the branch `skills/decision`:

- `registry.SkillSpec.ContentHash`, from the bytes the registry parsed;
  `GET /api/skills` carries `content_hash`.
- `features/chat-stream/composer-pick.ts` — the decisions, pure — and
  `PickedSkillChip.svelte`; `Chat.svelte` calls them: the pick, the send guard
  before any route, the snapshot and the restore, the activation counter,
  the provisional clear.
- The client wrappers carry `skill` and `skill_hash`; `skill_refused`
  survives a 400 and the terminal frame.
- Nine unit assertions — the decision table; a server test for the hash;
  six Playwright cases under `@scenario:chat.skill-pick`, which now claims
  web coverage; the Quick Chat slash test rewritten to the chip.

Evidence — every guard earned on its plant, the source restored after each
(`/tmp/s2b_plants.py`, 7 of 7, and the dropped-stream case on its plant):

| Test | Plant it fails on |
|---|---|
| the unit table | the whole draft consumed for the query; the agent-chat branch removed; the hash check removed; the files guard removed |
| the browser cases | the chip not rendered; `skill` not sent; the restore on a refusal removed |

A sixth browser case drives a stream that drops while a pick is on it: it
reconciles once, is never re-posted as a synchronous send, and the draft is
not handed back as if nothing had been stored — earned on its plant, the pick
no longer counted as a reason to reconcile.
