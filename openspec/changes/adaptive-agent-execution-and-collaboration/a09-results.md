---
id: openspec.changes.adaptive-agent-execution-and-collaboration.a09-results
title: A09 managed local jobs
type: note
area: openspec
status: active
summary: Job identity, ownership, crash boundaries and local execution checks.
tags: [openspec, chat]
updated: 2026-12-26
---
# A09 managed local jobs

The S08 foreground shell starts a process, waits for it, and returns one
bounded result. A repeated command is a new launch. There is no durable
process identity, status query or independent cancellation. The existing
root execution ID can be reused across turns. A submission receipt alone
cannot identify an individual process.

The explicit agent operation is `karta job run --json '{"command":"printf ready","timeout_seconds":30}'`.
It blocks inside the tool call. Only a root run with the shell capability
can admit a job. The daemon provides `GET /api/sessions/{sessionId}/jobs/{jobId}`
and `POST /api/sessions/{sessionId}/jobs/{jobId}/cancel` for the session
owner. Both return the current bounded snapshot. A missing or unauthorized
job returns the same refusal.

The contract change adds two session job paths, an optional managed_job
timeline payload, the managed_job event kind and a bounded status schema.
Cancellation accepts an empty JSON object. Regenerate the server, Go client
and TypeScript schema with `task codegen`. Run the contract gate with
`CONTRACT_CHANGE=1` for this declared change.

## Lifecycle

One attempt and tool call in the owning session identify an invocation.
A new attempt or call can intentionally repeat the same work. The receipt
binds the execution, agent, ward and request fingerprint to an opaque ID.
The accepted receipt and corresponding timeline row commit together before
launch. The runtime records running only after successful process creation.
Cancellation requests mark a pending transition. A process already finished
successfully retains its successful outcome. The terminal receipt and event
commit together. No command body, PID or output text is added to the receipt.

An earlier daemon's accepted, running or cancelling job becomes interrupted
during orphan recovery. This covers both sides of process creation. Recovery
does not infer ownership from a PID, signal an unknown process, relaunch
work or issue an answer. Existing terminal outcomes remain readable to an
authorized owner.

## Foreground baseline

The S08 shell fixture ran 30 measured commands per case with one warm-up,
one Go CPU, Linux amd64, Go 1.27.5 and a disposable home. Median wall
time was 55,395 µs for a short print and 82,091 µs for a 20 ms sleep.
Median process waits were 54,582 µs and 80,998 µs. These include shell
startup and profile execution.

```sh
cd agent-jk
GOWORK=off go test -run '^Test(TurnShellPhases|ShellInterruptedCapture|ShellLocalIsolation)$' -bench '^BenchmarkTurnShell$/^(slow|short)$' -benchtime=30x -cpu=1 -count=1 ./wardtools
```

## Reliability checks

Twenty simultaneous deliveries in SQLite reserved one launch. Twelve
duplicates of a running engine invocation returned the same identity.
The changed-payload conflict was refused. A new attempt could launch the
same work. Twelve cancellation and exit races each settled once. The
restart fixture covered accepted, running, cancelling and already finished
receipts. A rejected timeline insert rolled back the associated transition.

The embedded product ran success, nonzero exit, timeout and owner
cancellation through a newly registered ward agent. A second session
could not cancel those jobs. The original four sends took eight provider
requests. Reconnect delivered the same terminal snapshots. After a clean
restart the cancelled receipt remained readable. An abrupt restart during
a fifth job produced an interrupted receipt, one marker write and no
further model call. The surviving fixture process was bounded to two
seconds. A lost daemon cannot confirm the exit of an unowned process.

The review prompted fixes for the script bridge, authorization of
registered agents named root, redaction of tool output, cancellation
before launch confirmation, failed settlement and clearing receipts.
The first product run also revealed that the mutation guard needs JSON.
The cancellation contract now requires an empty JSON object.

```sh
cd engines/einohand
GOWORK=off go test -race -count=1 -run 'Test(ManagedJob|Job)' . ./lib/store
cd ../../daemon
GOWORK=off ZBOT_CONFORMANCE=1 ZBOT_CONFORMANCE_TARGET=product go test -race -count=1 -run '^TestManagedJobsOnProduct$' ./apiconformance
```

The product uses the ordinary trusted shell, including its platform
limits. It does not sandbox commands. Detached work is unsupported.
The process timeout is at most 300 seconds. A permanent database failure
can prevent settlement until the store is available again. In that case
the owner sees interruption rather than a guessed exit code. Roll back
only after settling outstanding work. Restore the prior engine, daemon,
contract and clients together and retain the additive receipt table.
