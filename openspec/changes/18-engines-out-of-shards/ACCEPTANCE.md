# Acceptance — 18-engines-out-of-shards

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`.

`pass` runs the named top-level tests with `-race` and requires every
`--- PASS: <name> (` line, failing on any `--- FAIL:`, `panic:` or `FAIL`
(`go test`'s exit code is never trusted):

```bash
pass() (
  dir=$1; pkg=$2; shift 2
  cd "$dir" || exit 1
  output=$(GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v -run "^($(printf '%s|' "$@" | sed 's/|$//'))$" "$pkg" 2>&1 || :)
  if printf '%s\n' "$output" | grep -Eq '^--- FAIL:|^panic:|^FAIL([[:space:]]|$)'; then printf '%s\n' "$output"; exit 1; fi
  for name in "$@"; do printf '%s\n' "$output" | grep -Eq "^--- PASS: ${name} \(" || exit 1; done
)
```

- [ ] **AC1 — The move is whole and green.** The engine is a module under
  `engines/`, gone from the shard, its whole suite passing with `-race`.

```bash
rm -f /tmp/ac18s-1.log; test ! -d shards/engine/eino && test -f engines/eino/go.mod && grep -q '^module zbot/engine/eino' engines/eino/go.mod && ( cd engines/eino && GOWORK=off CGO_ENABLED=1 go test -race -count=1 ./... >/tmp/ac18s-1.log 2>&1 ); test -s /tmp/ac18s-1.log && ! grep -qE '^(--- FAIL|FAIL|panic:)' /tmp/ac18s-1.log && grep -q '^ok' /tmp/ac18s-1.log && echo "AC1 MET"
```

- [ ] **AC2 — The boundary.** No file outside `engines/` imports Eino; no
  shard or kernel package imports an engine; the engine's own closure is
  clean, standalone.

```bash
! ( grep -rl 'cloudwego/eino' --include='*.go' shards zh daemon agent-jk desktop 2>/dev/null | grep -q . ) && ! ( grep -rlE '"zbot/engine/' --include='*.go' shards zh 2>/dev/null | grep -q . ) && pass engines/eino . TestBoundary && echo "AC2 MET"
```

- [ ] **AC3 — The seam is the slot's type.** The consumer pieces know
  `domain.AgentEngine`, not an engine; the engine's piece publishes the seam.

```bash
pass shards/engine ./intentpiece TestEngineSlotIsTheSeam && pass shards/engine ./recoverypiece TestEngineSlotIsTheSeam && pass engines/eino ./piece TestPiecePublishesTheSeam && echo "AC3 MET"
```

- [ ] **AC4 — The rules are gates; the workspace and tasks follow.** The
  gate script knows engines; the workspace lists the module; the Taskfile
  covers it; `task gates` is green.

```bash
( export PATH="$HOME/go/bin:$PATH"; task gates >/tmp/ac18s-4.log 2>&1 && grep -q 'gates: OK' /tmp/ac18s-4.log ) && grep -q './engines/eino' go.work && grep -q 'engines/\*/' Taskfile.yml && grep -q 'ENFORCED_ENGINES' scripts/gates.sh && echo "AC4 MET"
```

- [ ] **AC5 — The documents and the record.** The map, the layout record and
  the rules say `engines/`; the shard no longer claims the engine; the
  engine's document moved with it; the change validates.

```bash
grep -q 'engines/' AGENTS.md && grep -q 'engines/' docs/architecture/goal-repository-layout.md && grep -q 'engines/' docs/development/go-rules.md && test -f engines/eino/AGENTS.md && ! grep -q 'the ONLY code that imports eino' shards/engine/AGENTS.md && ( export PATH="$HOME/go/bin:$PATH"; openspec validate 18-engines-out-of-shards 2>&1 | grep -q 'is valid' ) && echo "AC5 MET"
```

## Each one FAILED on `main` first

Run against `main` `8b413a5` (the main checkout), each command exactly as
written, exit codes captured without pipes:

| AC | On `main` | Exit |
|---|---|---|
| AC1 | `test ! -d shards/engine/eino` is false (the directory is still in the shard), the chain stops before `test -s /tmp/ac18s-1.log` (just removed) | 1 |
| AC2 | the first clause finds Eino under `shards/` (`!(…)` false); no output | 1 |
| AC3 | `pass shards/engine ./intentpiece …` → `stat …/intentpiece: …` / `--- PASS` absent | 1 |
| AC4 | `go.work` has no `./engines/eino` | 1 |
| AC5 | `AGENTS.md` has no `engines/`; `openspec validate` has no change | 1 |

## The baseline

The engine's suite, `-race`, before and after the move (task 1.1, 1.2):

| | Command | Result |
|---|---|---|
| `main` `8b413a5` | `cd shards/engine && GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v ./eino/` | `ok zbot/shard/engine/eino 212.734s`; **410 `--- PASS:`**, 0 `--- FAIL:` |
| pre-commit tree (11:42, before the three seam tests were written) | `cd engines/eino && GOWORK=off CGO_ENABLED=1 go test -race -count=1 -v ./...` | `ok zbot/engine/eino 210.337s`, `ok zbot/engine/eino/piece 2.344s`; **415 `--- PASS:`** = the same 410 names (`diff` of the sorted sets: identical) + the piece's 5; 0 `--- FAIL:` |
| branch `6440a8f` | `task test:engines` | `ok zbot/engine/eino 208.375s`, `ok …/piece 2.492s` |
| final HEAD | `cd engines/eino && go test -race -count=1 -v ./...` | 417 `--- PASS:` = 410 + `TestBoundary` + the piece's 6 (`TestPiecePublishesTheSeam` added in `d89e4b1`); 0 `--- FAIL:` |

The shard module after the move: 19 packages `ok` (`shards/engine`, `-race`);
its Eino requires 3 → 0; its `go.mod` never references `zbot/engine`.

## The one-shot (2026-12-07, `5a92bbb`)

**`ALL ACS MET`, exit 0.** Inside the verify that preceded it on
`d09c597` (the only code commit after it is docs): 271 Playwright tests,
both WebKitGTK parity tests, three conformance runs `ok`, `gates: OK`,
`hygiene gates: OK` with the engine measured (deadcode 0 = baseline,
nolint 110 = baseline), `bundle: OK`. Review: three rounds, 1 P0 + 2 P1 +
14 P2, every one fixed and re-verified by running (`tasks.md` 5.1).
