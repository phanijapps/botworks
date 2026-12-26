# Acceptance — 11-desktop-app

Exactly five, each a command. Each was run against `main` before any
implementation and FAILED (recorded below); each must pass on the branch;
the one-shot must print `ALL ACS MET`.

- [ ] **AC1 — The module exists and is bounded.** `desktop/go.mod` is
  `module zbot/desktop`; both AGENTS.md files exist; rule 6.5 is in the gate
  and in go-rules (which writes its sub-rules inline as `**6.x**`, as 6.3
  and 6.4 are).

```bash
[ -f desktop/go.mod ] && grep -q '^module zbot/desktop' desktop/go.mod \
&& [ -f desktop/AGENTS.md ] && [ -f desktop/sidecar/AGENTS.md ] \
&& grep -q 'rule 6\.5' scripts/gates.sh && grep -q '\*\*6\.5\*\*' docs/development/go-rules.md \
&& echo "AC1 MET"
```

- [ ] **AC2 — It builds with the tree, and its closure is the contract's.**
  `task build:desktop` makes the shell and the product beside it; `-h` works
  headless (flags parse before any window); the shell's production closure
  under `zbot/` is exactly itself and `zbot/daemon/apiclient`.

```bash
( task build:desktop >/dev/null 2>&1 ) && [ -x desktop/bin/karta ] && [ -x desktop/bin/agent-jk ] \
&& desktop/bin/karta -h 2>&1 | grep -q -- '-daemon' \
&& [ -z "$(cd desktop && CGO_ENABLED=1 GOWORK=off go list -deps -tags gtk3 . | grep '^zbot/' | grep -vE '^zbot/(desktop|daemon/apiclient)(/|$)')" ] \
&& echo "AC2 MET"
```

- [ ] **AC3 — The process manager is proven, headless, against the real
  product.** `task test:desktop` passes: the sidecar unit tests (fake
  daemon) and the env-gated run that starts the real `agent-jk` in a
  throwaway home, reaches `/healthz`, fetches `/`, stops it, sees the port
  closed.

```bash
( task test:desktop >/tmp/test_desktop.log 2>&1 ) && grep -q 'desktop conformance: ok' /tmp/test_desktop.log \
&& echo "AC3 MET"
```

- [ ] **AC4 — The boundary is enforced, not stated.** `task lint:desktop`,
  `task gates` and `task hygiene` are green; a planted shard import under
  `desktop/` fails `task gates` by rule 6.5; with the plant removed the
  gate is green again.

```bash
( task lint:desktop >/dev/null 2>&1 ) && ( task hygiene >/dev/null 2>&1 ) \
&& ( printf 'package sidecar\nimport _ "zbot/shard/memory/textutil"\n' > desktop/sidecar/plant.go; task gates 2>&1 | grep -q 'rule 6\.5'; rm -f desktop/sidecar/plant.go ) \
&& ( task gates >/dev/null 2>&1 ) && [ ! -e desktop/sidecar/plant.go ] \
&& echo "AC4 MET"
```

- [ ] **AC5 — The record says it landed.** README, root AGENTS.md, go-rules
  and the Taskfile EACH name `build:desktop` (one grep per file — a single
  `grep -q` over several files passes when any one matches); the spec delta validates; every
  spec validates; `task verify` is green with the three new tasks inside.

```bash
grep -q 'build:desktop' README.md && grep -q 'build:desktop' AGENTS.md && grep -q 'build:desktop' docs/development/go-rules.md && grep -q 'build:desktop' Taskfile.yml \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate 11-desktop-app 2>&1 | grep -q 'is valid' ) \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate --all 2>&1 | grep -q ' 0 failed' ) \
&& ( task verify >/dev/null 2>&1 ) && echo "AC5 MET"
```

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
[ -f desktop/go.mod ] && grep -q '^module zbot/desktop' desktop/go.mod && [ -f desktop/AGENTS.md ] && [ -f desktop/sidecar/AGENTS.md ] && grep -q 'rule 6\.5' scripts/gates.sh && grep -q '\*\*6\.5\*\*' docs/development/go-rules.md && \
( task build:desktop >/dev/null 2>&1 ) && [ -x desktop/bin/karta ] && [ -x desktop/bin/agent-jk ] && desktop/bin/karta -h 2>&1 | grep -q -- '-daemon' && [ -z "$(cd desktop && CGO_ENABLED=1 GOWORK=off go list -deps -tags gtk3 . | grep '^zbot/' | grep -vE '^zbot/(desktop|daemon/apiclient)(/|$)')" ] && \
( task test:desktop >/tmp/test_desktop.log 2>&1 ) && grep -q 'desktop conformance: ok' /tmp/test_desktop.log && \
( task lint:desktop >/dev/null 2>&1 ) && ( task hygiene >/dev/null 2>&1 ) && ( printf 'package sidecar\nimport _ "zbot/shard/memory/textutil"\n' > desktop/sidecar/plant.go; task gates 2>&1 | grep -q 'rule 6\.5'; rm -f desktop/sidecar/plant.go ) && ( task gates >/dev/null 2>&1 ) && [ ! -e desktop/sidecar/plant.go ] && \
grep -q 'build:desktop' README.md && grep -q 'build:desktop' AGENTS.md && grep -q 'build:desktop' docs/development/go-rules.md && grep -q 'build:desktop' Taskfile.yml && openspec validate 11-desktop-app 2>&1 | grep -q 'is valid' && openspec validate --all 2>&1 | grep -q ' 0 failed' && \
( task verify >/dev/null 2>&1 ) && echo "ALL ACS MET"
```

## Verified to FAIL (2026-12-06, `main` @ `f50edd0`, before implementation)

Each AC's block run alone: AC1 fails at `[ -f desktop/go.mod ]` (no
`desktop/`); AC2 at `task build:desktop` (no such task); AC3 at
`task test:desktop`; AC4 at `task lint:desktop`; AC5 at the README grep.
The one-shot dies at its first line.

## Operator acceptance (not an AC — it needs a display)

```sh
task build:desktop && ./desktop/bin/karta
```

A window titled Karta opens, shows "Starting Karta" for a moment, then the
product's UI, logged into the same `~/.zbot` the browser tab used. Closing
the window ends the `agent-jk` process (`pgrep -f agent-jk` finds nothing
afterwards).

## Amendments (2026-12-06, during 4.3 — from running the ACs)

- **AC1** — go-rules writes rule 6's sub-rules inline (`**6.4** (06)`, `**6.3** (08)`); 6.5 follows the document's form, so the clause matches `**6.5**` rather than a line starting `6.5`.
- **AC4** — its `task lint:desktop` found the task still passing `-tags` to golangci-lint (v2 wants `--build-tags`); fixed in the Taskfile. The plant half behaved as written: rule 6.5 failed by name on the planted shard import (as a `go list` failure the gate reports rather than swallows), and the gate was green again once the plant was removed.
- **AC5** — `grep -q pat f1 f2 f3` passes when ANY file matches; the clause is now one grep per file. Running it also found go-rules' 6.5 did not name `build:desktop` — it does.
