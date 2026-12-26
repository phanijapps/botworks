---
id: docs.testing.testing
title: Testing
type: narrative
area: testing
status: active
summary: How this repository is verified: every unit standalone under -race, the real drivers, guards that must fail on their plant, and the oracles.
tags: [testing, reliability]
updated: 2026-12-23
---
# Testing

Verification is cheap and deterministic, and it is run — never claimed from reading code. `task verify` is the whole of it: the backend (`verify:backend`: gates, codegen and its drift check, gofmt and lint over every module, every module's `-race` tests including the real LadybugDB driver, the product conformance suite), the UI's checks (`check:frontend`: `svelte-check`, the unit guards, the static build) and the docs gate (`docs:check`).

## The suites

| Command | What it proves |
|---|---|
| `task test:zh` | every zh package, standalone (`GOWORK=off`), `-race`; the purity test in each package fails the build on a non-stdlib import |
| `task test:shards` | every shard module, standalone, `-race`, cgo on; each shard's `boundary_test.go` walks the full `-test` closure |
| `task test:engines` | every engine, standalone, `-race`; the engine's suite and its own boundary test |
| `task test:daemon` | the daemon standalone, `-race`, with the reference ward host; the engine's own boot test rides here |
| `task test:conformance` | **the oracle**: builds `zbotd` fresh, starts it in a throwaway home, drives every scenario through the generated client and SSE |
| `task test:conformance:product` | the same scenarios against the product binary |
| `task check:frontend` | the UI's fast checks — `svelte-check`, the unit guards, the static build |
| `task test:frontend` | the Playwright suite — explicit, not in `verify` |

The real drivers are env-gated: `ALAYA_DRIVER=ladybug` runs the memory shard against the real LadybugDB engine (`task test:shards` does), and the first-hand lesson is recorded: **a fake that agrees with the code proves nothing** — the oracles drive the real binary.

## Guards must be earned

A new test proves itself by failing: **reintroduce the defect, watch the test fail, restore.** A guard that has never failed is a hope. The same holds for the docs gate, which plants six defects into a small tree on every run and asserts each one fails.

## Characterization tests

Where current behavior is buggy but its fix is out of scope (F-15, F-23, F-24,
F-30), the rule is a **characterization test that pins the bug** plus a ledger
entry in the owning follow-up — never a silent comment. When the follow-up
lands, the test flips to assert the fixed semantics. Current pinned-bug tests:
`chat/emit_test.go`,
`recalleval` vector-insensitivity.

## The documentation gate

`task docs:check` (`scripts/docs.mjs check`) guards the documentation tree the way the other gates guard code. On every file under `docs/` and `openspec/` it requires the frontmatter block — `id`, `title`, `type`, `area`, `status`, `summary`, `tags` from the one vocabulary in [`docs/tags.yaml`](../tags.yaml), `updated` — and it checks that a `related` id exists, that rule numbering is contiguous, that every relative link resolves, and that the generated index ([`docs/index.md`](../index.md), [`docs/index.json`](../index.json), [`docs/rules-index.md`](../rules-index.md)) is current with the files. `node scripts/docs.mjs selftest` plants one defect of each kind — six — and asserts that every one fails. `task docs:index` regenerates the index; the gate is inside `task verify`.

The index is what an agent searches. `node scripts/docs-guide.mjs search <words>` matches title, summary, tags and area first, and when that finds fewer than five records, the text of the files; it prints each match with its path. With no arguments the script prints the guide — the map by area, how rules are cited, and that search command — which is what the Codex `SessionStart` hook in `.codex/hooks.json` hands a session when it starts, and again after a compaction.

## The testing rules

One per file under [rules](rules/): the race-test invocations (3.1), the test floors (4.1, 4.2), the retired warm-run rule (4.3), the conformance suite's opt-in (5.6), and [the plant rule](rules/rule_06.md). [The rules index](../rules-index.md) maps every citation.
