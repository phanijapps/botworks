---
id: openspec.changes.adaptive-agent-execution-and-collaboration.a03-results
title: A03 shared memory preparation measurements
type: note
area: openspec
status: active
summary: Scoped recall, source dates, correction coverage and combined follow-up costs.
tags: [openspec, chat]
updated: 2026-12-26
---
# A03 shared memory preparation

The baseline uses the A04 runtime at `71d216e0` with the new synthetic
fixtures. The same local Alaya graph supplies the user correction, a shared
duplicate, an unresolved disagreement, an oversized appendix and two private
ward findings. The correction replaces a June date with July. A separate
source dates the July finding to May 22 and an August risk to May 23.

| Excerpt including headings | Before bytes | After bytes | Current copies before → after | Eligible facts after |
| --- | ---: | ---: | ---: | ---: |
| Quick Chat | 414 | 400 | 2 → 1 | 2/2 |
| Agent without ward | 8,540 | 416 | 2 → 1 | 2/2 |
| Observatory agent | 8,567 | 476 | 2 → 1 | 3/3 |

Both paths retain the user correction's save date and the separate validity
dates. Only the Observatory agent sees its private fact. Neither path sees
the retired June record or the second ward's private fact. The agent baseline
included the appendix and lost dates. Both paths now disclose the omission.
The incomplete excerpt supplies no facts to Quick Chat's short-turn allowance.

## Matched turns

Linux amd64, Go 1.27.5, Xeon Gold 6140, default parallelism of 72. Each
benchmark uses a warm-up and 30 measured sends in fresh stores. The combined
case adds memory to the [A04 history fixture](a04-results.md) and asks about
the corrected Harbor date. The local provider checks the source, instruction,
correction, unresolved risk and tool pairing. The ordinary recall control
uses the existing suggested search skill fixture.

| Workload | Estimated input before → after | Request bytes before → after | Median µs before → after | p95 µs before → after |
| --- | ---: | ---: | ---: | ---: |
| Quick Chat recall | 958 → 958 | 2,776 → 2,776 | 1,875 → 2,239 | 2,134 → 3,516 |
| Quick Chat with history | 9,431 → 9,426 | 28,196 → 28,181 | 7,860 → 7,850 | 12,102 → 10,896 |
| Agent with history | 12,183 → 9,475 | 36,452 → 28,328 | 8,457 → 8,218 | 13,048 → 13,483 |

All sends used one provider request and zero tools. The ordinary recall
control used 340 evidence bytes and loaded no skill. The agent follow-up
used 22.2% less estimated input. The local timings varied and Quick Chat's
ordinary recall median increased. These estimates measure request preparation.
The provider reports scripted usage, so the results give no production
latency or billing estimate.

The read-only review found a provenance gap for one-hop graph hits and
Quick Chat. Both paths now label direct and one-hop graph evidence. The
table includes those labels. Tests cover graph-only and mixed-lane results.

## Reproduction and rollback

From `daemon/` with the repository's local dependencies installed, run

```sh
GOWORK=off go test -run '^TestSharedRecall' -v -count=1 -bench '^(BenchmarkHarborRecall|BenchmarkSharedRecall)$/^(recall|agent|chat)$' -benchtime=30x ./boot
```

The allowance covers escaped bullets and the omission notice. Fixed prompt
framing is additional. Only exact trimmed statements are combined. Conflicting
wording without an explicit revision remains visible. A record outside the
lookup limit cannot be recovered during preparation. To roll back, restore
the A04 recall adapters, prompt rendering and tests together. Stored facts,
revision links and conversation history require no migration.
