---
id: docs.testing.rules.rule_01
title: The race-test tasks are the unit of proof
type: rule
area: testing
status: active
summary: task test:zh / test:shards / test:engines / test:daemon / test:agent-jk / test:cli / test:desktop / test:conformance:product always run with -race; nobody "temporarily" drops it.
tags: [rules, testing]
updated: 2026-12-23
rule_id: "3.1"
legacy_path: docs/ENGINEERING_RULES.md
---
# The race-test tasks are the unit of proof

`task test:zh` / `test:shards` / `test:engines` / `test:daemon` /
   `test:agent-jk` / `test:cli` / `test:desktop` /
   `test:conformance:product`
   always run with `-race`; nobody "temporarily" drops it. **[gate]** (`task gates`
   rule 3.1 reads the Taskfile: a test task without `-race` fails). The
   one exception is named where it runs: the WebKitGTK parity test in
   `test:desktop` is not under `-race` — ThreadSanitizer and WebKitGTK's
   signal-based GC abort each other in one process (13/15, measured);
   each parity test is its own test process (16, measured: a second
   WebKitGTK session in one process aborts inside GTK). The gate's check
   was fail-open until 16 — it reported from a pipeline subshell, where
   its failure never reached the verdict, and a planted violation still
   printed `gates: OK`; it now collects first and reports in the main
   shell, and the plant fails as it should.
   *Why:* F-22 (`atomicAdd` that wasn't) shipped invisible until a concurrent
   test ran under the detector.
