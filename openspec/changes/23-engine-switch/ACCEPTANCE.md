# Acceptance — 23-engine-switch

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`.

- [ ] **AC1 — Two products, one engine each.** Both builds succeed; the
  default carries no einohand code, the hand build no eino compaction
  notice.

```bash
rm -f agent-jk/bin/agent-jk agent-jk/bin/agent-jk-hand && ( export PATH="$HOME/go/bin:$PATH"; task build:agent-jk >/tmp/ac23-1a.log 2>&1 && task build:agent-jk-hand >/tmp/ac23-1b.log 2>&1 ) && test -s agent-jk/bin/agent-jk && test -s agent-jk/bin/agent-jk-hand && [ "$(strings agent-jk/bin/agent-jk | grep -c 'einohand: ')" = "0" ] && [ "$(strings agent-jk/bin/agent-jk-hand | grep -c 'einohand: ')" -gt 0 ] && [ "$(strings agent-jk/bin/agent-jk-hand | grep -c 'model-based compaction')" = "0" ] && echo "AC1 MET"
```

- [ ] **AC2 — The shared recipe names no engine.** No file the hand
  build compiles (untagged) carries an engine-typed line; each engine's
  lines live in files its build alone compiles.

```bash
for f in daemon/boot/*.go; do case "$f" in *_test.go) continue;; esac; case "$(head -n 1 "$f")" in "//go:build"*) continue;; esac; if grep -qE 'einoengine\.|"zbot/engine/(eino|einohand)(/[^"]*)?"' "$f"; then echo "engine-typed line in a shared file: $f"; exit 1; fi; done && test -f daemon/boot/engine_eino.go && test -f daemon/boot/engine_einohand.go && grep -q '^//go:build !einohand' daemon/boot/engine_eino.go && grep -q '^//go:build einohand' daemon/boot/engine_einohand.go && echo "AC2 MET"
```

- [ ] **AC3 — The hand build is measured.** Vet, lint and the daemon's
  tests under the tag; the gates vet both builds.

```bash
( export PATH="$HOME/go/bin:$PATH"; task check:daemon-hand >/tmp/ac23-3.log 2>&1 && grep -q '^hand: OK' /tmp/ac23-3.log && task gates >/tmp/ac23-3g.log 2>&1 && grep -q 'gates: OK' /tmp/ac23-3g.log ) && echo "AC3 MET"
```

- [ ] **AC4 — Conformance on both products.** The suite passes against the
  eino build and the hand build, including the one-schema scenario.

```bash
( export PATH="$HOME/go/bin:$PATH"; task test:conformance:product >/tmp/ac23-4a.log 2>&1 && task test:conformance:product-hand >/tmp/ac23-4b.log 2>&1 ) && grep -q '^ok' /tmp/ac23-4a.log && grep -q '^--- PASS: TestScenarios' /tmp/conformance-product-hand.log && grep -qE '^\s+--- PASS: TestScenarios/research.one-schema-run' /tmp/conformance-product-hand.log && echo "AC4 MET"
```

(`test:conformance:product` runs without `-v`, so its proof is the `ok`
line; the hand task writes its full `-v` log to
`/tmp/conformance-product-hand.log`, where the one-schema subtest is
named.)

- [ ] **AC5 — The documents and the record.** The map and the boot document
  name the two builds; the change validates.

```bash
grep -q 'build:agent-jk-hand' AGENTS.md && grep -q 'engine_einohand.go' daemon/boot/AGENTS.md && grep -q 'two builds' docs/product/product-context.md && ( export PATH="$HOME/go/bin:$PATH"; openspec validate 23-engine-switch 2>&1 | grep -q 'is valid' ) && echo "AC5 MET"
```

## Each one FAILED on `main` first

Run against `main` `99a786c` (the main checkout), each command exactly as
written:

| AC | On `main` | Exit |
|---|---|---|
| AC1 | `task build:agent-jk-hand` does not exist (`task: Task "build:agent-jk-hand" does not exist`) | 200 |
| AC2 | the loop names `daemon/boot/boot.go` (an engine-typed line in a shared file); `engine_eino.go` does not exist | 1 |
| AC3 | `task check:daemon-hand` does not exist | 200 |
| AC4 | `task test:conformance:product-hand` does not exist | 200 |
| AC5 | `grep -q 'build:agent-jk-hand' AGENTS.md` finds nothing | 1 |

AC2 was restated during implementation: the first form excluded only the
two wiring files by name, which flagged the three files that carry the
`!einohand` tag — and the rule that matters is "no engine-typed line in a
file both builds compile", so the command now skips every tagged file.

Measured on `main` for the baseline (task 23.1): `build:agent-jk` and
`build:desktop` succeed; `strings agent-jk/bin/agent-jk | grep -c
'einohand: '` → 0 — the product carries no einohand code.

## Plants (each restored byte-identical)

| Guard | Plant | What failed |
|---|---|---|
| 23.2 the eino lines behind the tag | an `einoengine` import left in `boot.go` | AC2 names `daemon/boot/boot.go` |
| 23.3 one wiring file per build | the tag inverted on `engine_einohand.go` | the default build: `method mounts.mountEngine already declared at boot/engine_eino.go:30:18` |
| 23.4 the hand build is measured | the tag dropped from `check:daemon-hand`'s name check | exit 201, no `hand: OK` (no test to run) |
| 23.5 the one-schema run | einohand's `bindTools` offering a second definition | the scenario: "the einohand build offered 2 tool definitions; the run must offer exactly one" |

## The one-shot (2026-12-07, `3edbe1e`)

**`ALL ACS MET`, exit 0.** The verify before it on the same commit:
`VERIFY_EXIT=0` — 271 Playwright tests, both WebKitGTK parity tests,
`gates: OK` (each daemon build's closure carries one engine),
`hygiene gates: OK`, `bundle: OK`, `check:daemon-hand` → `hand: OK`, and
both conformance runs `ok` (the hand log names
`TestScenarios/research.one-schema-run` PASS, 0.32 s).

## Plants, round 2 (each restored byte-identical)

| Guard | Plant | What failed |
|---|---|---|
| the persona's roster marker only for the engine that fills it | einohand told it renders the roster | `TestHandBuildMountsEinohand`: "einohand does not fill the roster marker" |
| one engine per closure, fail closed | the eino file tagged out; a nonexistent `go list` pattern | "the hand daemon reaches eino …"; "go list over the default daemon failed" |
