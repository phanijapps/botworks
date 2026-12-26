---
id: openspec.changes.adaptive-agent-execution-and-collaboration.a10-results
title: A10 event-driven monitoring
type: note
area: openspec
status: active
summary: Measured local wait costs, bounded progress and reconnection checks.
tags: [openspec, chat]
updated: 2026-12-26
---
# A10 event-driven monitoring

The A09 baseline already waits inside the tool call. It emits accepted,
running and terminal frames and makes zero monitoring requests. The S08
foreground shell can emit one elapsed-time notice after ten seconds. The
polling control deliberately adds three status reads before the same
work, using the scripted provider. It measures avoidable model work, not
a claim about typical user behavior.

The local engine fixture runs a newly registered agent with its own ward.
One warm-up and 30 measured turns per case use Go 1.27.5, one scheduler CPU
and fresh session IDs. The fake shell completes immediately. Turn time
includes orchestration and persistence, not a training workload. The
notification interval runs from process completion to bus publication.
The subscriber holds two events and deliberately does not drain them.

| A09 control | Monitoring calls | Estimated input | Job events | Wall p50/p95 µs | Notification p50/p95 µs |
| --- | ---: | ---: | ---: | ---: | ---: |
| Silent | 0 | 1,731 | 3 | 2,513/3,575 | 77/171 |
| 4,000 samples | 0 | 1,731 | 3 | 2,442/3,576 | 75/112 |
| Scripted polling | 3 | 5,440 | 3 | 4,264/5,328 | 76/94 |

The baseline does not yet consume the synthetic samples. The product
fixture also checks cancellation, reconnect, replay and interruption.
Recorded delays for ordinary shell work are in [A09](a09-results.md).

## Event-driven measurements

The fixture sends 4,000 distinct byte counts and repeats each count once.
The fake clock advances one millisecond per distinct count. The four
intermediate frames are one second apart. A quiet process sends no byte
samples. The existing wait notice can report elapsed time without a
percentage. The terminal event commits at joined process exit, before
output formatting. The test queue holds two events. The default eventbus
capacity is 256 events per subscriber.

| A10 case | Monitoring calls | Estimated input | Job events | Wall p50/p95 µs | Notification p50/p95 µs |
| --- | ---: | ---: | ---: | ---: | ---: |
| Silent | 0 | 1,710 | 3 | 3,238/4,384 | 95/222 |
| 4,000 samples | 0 | 1,710 | 7 | 3,720/6,209 | 87/194 |
| Scripted polling | 3 | 5,419 | 3 | 5,391/8,572 | 98/138 |

The difference from the polling control is 3,709 estimated input tokens.
There was no polling overhead to remove from A09. Burst orchestration adds
four durable progress writes. Notification timing measures the local bus
handoff, not rendering or network delivery. The slow subscriber test
evicted even the terminal event, then recovered the job frames in order
from the durable cursor. The product test reconnected and recovered the
terminal snapshot without repeating work.

## Combined regression

The new agent received the user's corrected July finding, the unresolved
August risk, its ward's private finding and the original report. It saw no
other ward or child evidence. The malformed first command was refused.
The corrected job ran once. A checkpoint and tool-free streamed answer
produced one saved reply. The four requests used 102,054 estimated input
tokens. The first request omitted 21 optional report bodies. Later rounds
conservatively restored eligible history after new tool activity. The
single-turn narrow controls still used 8,622 estimated tokens in Quick Chat
and 9,323 in the agent run. The 1,000-row controls used 14,544 and 15,193.
The ordinary Quick Chat recall stayed at 958.

Review found that a cleared stream cursor could hide future jobs and
that the assistant intent could retain command text. The store now
recovers from a deleted session cursor. The engine preserves call IDs
while redacting managed arguments and rechecking live evidence access.

## Reproduction and rollback

```sh
cd engines/einohand
GOWORK=off go test -count=1 -cpu=1 -v -run '^TestManagedMonitoring$' .
cd ../../daemon
GOWORK=off go test -race -count=1 -run 'Test(AdaptiveExecution|SharedRecall|FocusedHistory|AgentAnswerPreview|FragmentedToolDispatch|Harbor|RealmWiring|QuickChatUsageAfterClear)' ./boot
GOWORK=off go test -race -count=1 -run 'TestManagedJobSlowSubscriber' ./server
GOWORK=off go test -count=1 -cpu=1 -run '^Test(FocusedHistory|SharedRecall|TurnFixture|ReleaseRegression)$' -bench '^(BenchmarkFocusedHistory|BenchmarkTurnObserved|BenchmarkSharedRecall|BenchmarkHarborRecall)$/(chat-(true|false)|history|chat_history|chat|agent|recall)$' -benchtime=30x ./boot
```

Progress reflects output bytes or elapsed time. A silent operation may
provide no intermediate measure of work. For rollback, settle live jobs
and restore the A09 process callbacks, job publication and stream handling
together. Keep all committed receipts and timeline events.

## Browser checks

The full Playwright run passed 372, skipped one and failed five. The
five cases were repeated individually on this tree and on the unchanged
A04 revision 71d216e0. Four passed on both trees. The dream-proposals
merge status assertion at tests/dream-proposals.spec.ts:94 failed on both
trees, matching the previous release note. The affected streaming, run
control and timeline cases passed. No settings code changed.
