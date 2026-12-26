---
id: docs.testing.reliability
title: Reliability
type: narrative
area: testing
status: active
summary: How the backend is verified: race tests, dependency gates and real-binary conformance.
tags: [reliability, testing]
updated: 2026-12-23
---
# Reliability

This is the guide to the checks that enforce Karta’s engineering rules.

| Command | What it checks |
| --- | --- |
| `task gates` | [Architecture and repository gates](../../scripts/gates.sh): package reachability, core/engine boundaries, retired names, generated-client discipline and tracked symlinks. Standalone dependency checks fail on a broken module instead of treating it as empty. |
| `task hygiene` | [Ratchet](../../scripts/hygiene-gates.sh) for dead code, oversized files, suppressions, markers, panics, `any` fields and lint findings. The limits are ceilings, not evidence that a new run passed. |
| `task verify:backend` | Formatting, gates, codegen/drift check, backend lint, race tests, backend/CLI builds, CLI checks, hygiene and both binary conformance suites. `task verify` currently delegates here. |
| `task test:conformance` and `task test:conformance:product` | Build fresh headless and product binaries respectively. Drive the same [scenario manifest](../../contracts/conformance-scenarios.json) using the generated client and SSE against a throwaway home. Ward scenarios depend on whether the binary binds the vault. |
| `task check:frontend`, `task test:frontend`, `task test:desktop` | Run separately when touching UI or desktop. Cover Svelte/build/budget checks, offline Chromium flows, and the sidecar/product/WebKitGTK desktop checks. The desktop parity test requires Xvfb on Linux; inspect any recorded skip. |

Scoped purity and boundary tests check the actual dependency graph, including
test imports. Start with [`zh/`](../../zh), the [engine boundary test](../../engines/einohand/boundary_test.go)
and the [Eino-free library test](../../engines/einohand/lib/boundary_test.go).

A **plant** deliberately violates a rule to prove that its check can detect the
violation. For a runnable example, the [WebKitGTK parity test](../../desktop/window_webkit_test.go)
accepts `KARTA_PARITY_PLANT=1`. [Engineering Rules](../rules-index.md)
records other checks and their negative controls. Unit tests use test doubles
or loopback servers, not live external services.

The [Taskfile](../../Taskfile.yml) defines the commands; [Quality Score](quality-score.md)
is an assessment, not a substitute for their results.
