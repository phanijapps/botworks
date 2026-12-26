# Go Engineering Rules — the one tree (zh, shards, daemon, agent-jk)

These rules govern the one tree's Go code (zh/, shards/, daemon/, agent-jk/). Each rule is one sentence, carries its
rationale, and names its enforcement — a rule without enforcement is dead paper
and does not belong here. The rules codify the review that produced change
`openspec/changes/archive/` (findings ledgers + GPT↔GLM
debate); the debate log there is the rationale archive.

Enforcement keys: **[gate]** = script wired into `task verify`; **[lint]** =
golangci rule in `golangci.yml` (the repo root); **[test]** = pinned by a test;
**[reviewer]** = zbot-reviewer checklist item (max one per section — more
reviewer-only rules than that is aspiration).

## 1. Naming and file-size budgets

1.1 No hand-written non-test `.go` file exceeds **500 LOC**. **[gate]**
   *Why:* past ~500 LOC a file starts owning several reasons-to-change.
   Why not smaller: the budget exists to force a conversation, not automatic
   splits — a file over budget is either split along a natural seam or added
   to the grandfather list with a recorded cohesion verdict and a remediation
   task.
   *Scope:* excludes generated code only (`daemon/server/apigen/`,
   `daemon/apiclient/gen.go` — by path). Setup tools under `*/tools/*` ARE
   measured (they are code too); rule 4.1 is what exempts them. Four grandfathers, each with its verdict in
   `scripts/gates.sh` (the LadybugDB driver core and its store, the
   in-memory driver fake that ships as production, the memory contract).
   *Enforced:* `scripts/gates.sh` rule 1.1 (and the hygiene ratchet's
   over_budget row, rule 7).
1.2 No `util`/`common`/`helpers`/`misc` packages or files; a file's name
   names its content (`mutate_skills.go`, not `mutate_misc.go`).
   **[gate]** (banned generic path segments) **+[reviewer]** (name QUALITY
   beyond the banned list is judgment, not grep)

1.3 Every exported symbol has a doc comment starting with the symbol name.
   **[lint]** (`revive:exported`)

## 2. Error and context discipline

2.1 Never blank-discard an error (`_ = f()`) outside test doubles — if a
   failure is deliberately tolerated, the discard matches a documented
   exclusion class in `golangci.yml`. **[lint]}
   (`errcheck` with `check-blank: true` + exclusion classes)
   *Why:* three live defects (F-15 chat, F-15 adapter, F-20 eval) were exactly
   this pattern. The exclusion CLASSES (each with its reason in the config):
   fire-and-forget durable-first emits (`bus.Publish`, `st.Append`,
   `st.AppendEvent`, `st.FinishExecution` — F-15 follow-up owns policy);
   best-effort cleanup (`.Close(`, `os.Remove`, zip/`Add`, glob/walk);
   JSON of internally-built shapes + SSE `Fprintf` to dying connections;
   `ROLLBACK` on failing tx paths; best-effort metadata (`secrets.Set`
   backup-restore, `Reload`, `MarkDistilled`, `time.Parse`,
   `storeSessionList`, `SetDefaultModel`, `UserHomeDir` — F-31 tracks
   hardening). Exclusions are class-wide: a NEW discard that merely matches
   a class is not automatically acceptable — the reviewer checks the class
   still fits (see 5.4).

2.2 Any function doing I/O takes `ctx context.Context` as its first parameter;
   `context.Background()`/`context.TODO()` are allowed only in `main`, tests,
   and goroutine-worker tops. **[gate]** (literal Background/TODO grep;
   every surviving site carries an inline `// ctx-ok: <ledger-id>` marker
   naming its owning follow-up — currently F-15 chat+adapter emits, F-19
   embedding worker, F-23 detach, the eval-harness root, the window's root
   ctx (`desktop/main.go`, `karta-root` — the one place a ctx begins in the
   window, cancelled when it exits), and the two
   composition-runtime worker-tops (the per-piece load ctx in
   `zh/compose/piece.go`, which IS the piece's lifetime and is
   cancelled at unload; and the drain barrier in `reconcile.go`, which
   must not be cancellable by a request ctx or a provider could tear down
   under a live consumer — composition-runtime D4/D5); the
   `alaya/internal/ladybug/` directory is exempt wholesale pending F-17).
   Since 10 the gate covers the whole tree — every module under `zh/`,
   `shards/`, `daemon/`, `agent-jk/`, `desktop/` — and the 29 sites 02–05 inherited are
   either marked with a `ctx-ok:` ledger id or gone; a new unmarked site
   fails `task gates` by file and line.
   **+[reviewer]** (signature shape — "new I/O function takes ctx first" —
   is not mechanically checkable)
   *Why:* cancellation is a caller right; the F-23 detach bug is what an
   undocumented Background() looks like.

2.3 Wrap errors with `%w` and a package prefix (`fmt.Errorf("pkg: ...: %w", err)`)
   when callers may inspect the cause. **[lint]** (`errorlint`) **+[reviewer]**
   (sampling for prefix style).

## 3. Concurrency and locking

3.1 `task test:zh` / `test:shards` / `test:engines` / `test:daemon` /
   `test:agent-jk` / `test:cli` / `test:desktop` / `check:daemon-hand` /
   `test:conformance:product-hand`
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

3.2 Shared mutable state (maps, counters) has one named owner and mechanism
   (mutex or atomics) declared at the field; no lock is held across external
   I/O or callbacks. **[reviewer]** (every new shared field) **+[test]** (the
   `contracttest` suite exercises concurrency under `-race` for engine seams)
   *Why:* names and comments do not establish atomicity — `atomicAdd` proved it.

3.3 Whoever creates a channel closes it exactly once, in the owner goroutine.
   **[test]** (engine event STREAMS are pinned by `contracttest`
   close-exactly-once on done/error/cancel; other channels are
   **[reviewer]**)

3.4 Every launched goroutine has a termination and completion owner (cancel
   path, done channel, or bounded lifetime). **[reviewer]**
   *Why:* the F-24 orphaned-run bug is a goroutine without an owner.

## 4. Testing floors and runtime budgets

4.1 Every package in the tree ships at least one `_test.go`; that it
   exercises the public entrypoints is the reviewer's + suite's job, not
   the gate's. Exempt (documented, and exactly the gate's list): thin
   `*/cmd/*` mains (via their `AGENTS.md`), `*/tools/*` one-shots (the
   vendoring tool), generated `*/apigen`, the `contracttest`
   test-infrastructure package (its suite runs in consumers' tests), the
   reference fakes `shards/engine/memtest` + `wardtest` (non-test files
   other packages' tests import), the product's root `zbot/agent-jk`
   (main's class; its subpackages are covered), and `daemon/mcpprobe`
   (exercised only through the daemon).
   **[gate]** (`go list` test-file existence) **+[reviewer]** (entrypoint
   coverage)

4.2 No live network in unit tests: external endpoints only via fakes,
   `httptest`, or injected factories (see the eino adapter's `newModel` seam).
   **[gate]** (literal-URL convenience calls — `http.Get("https://…")`;
   variable-URL calls, `Client.Do`, and other clients are **[reviewer]**)
   *Scope note:* `http.Get(server.URL)` against an httptest server is the
   sanctioned harness pattern.

4.3 (Retired with the donor, 10.) The donor's test suite had a warm-run
   wall-clock budget with a machine-qualified ledger. The one tree has no
   suite ledger; if one is wanted it is defined for `task verify` as a
   whole — until then this rule has no enforcement and, by the rule above,
   no body.
## 5. Review gates

5.1 Boundary checks are automated in `task gates`: no Eino import outside
   `engines/` (rule 6.6 — an engine is the only code that may import the
   agent framework); nothing under `zh/`, `shards/` or `engines/` imports
   `daemon/` or `agent-jk/`, and no shard imports an engine
   (constitution rule 3, rule 6.1/6.2/6.6). Every engine is measured
   standalone like a shard: its closure is `zbot/zh`, `zbot/shard/*` and
   itself. **[gate]**
   *Why:* these constitution boundaries were hand-run greps until 10;
   hand-run checks rot. The engine rule is about engines, not one package,
   since 18: a second engine must be admissible by living under `engines/`,
   not by widening a path list.

5.2 Every package directory under zh/, shards/, engines/, daemon/ and agent-jk/ carries an `AGENTS.md`
   (responsibility, boundaries, key entrypoints). **[gate]** (existence)
   **+[reviewer]** (content quality — responsibility/boundaries/entrypoints
   actually present)

5.3 Contract drift gate: `contracts/openapi.yaml` must be unchanged in a
   change that does not declare contract modification (opt-in:
   `CONTRACT_CHANGE=1` with the diff recorded in the change); and the
   generated bindings (apigen + apiclient + frontend client) must MATCH the
   contract — the gate regenerates via `task codegen`, names a missing
   generated file (a missing file hashes as nothing), and fails on any
   delta. **[gate]**

5.4 A change that alters any rule encoded here updates this document in the
   same change (constitution: docs move with the code). **[reviewer]**

5.5 The edges are gated (client-conformance, cli-foundation): (a) the
   shell's preferences are a server-only leaf — `daemon/uiprefs` is
   imported only under `daemon/{server,uiprefs,apiclient}` — today only
   `daemon/server` does (`daemon/cmd/zbotd` and the product's root are in
   the ban), and the file names `ui.yaml` /
   `ui.epoch` appear in no Go file outside
   `daemon/{uiprefs,server,apiclient,apiconformance}`
   (the generated client's doc comments carry the contract's text; the
   conformance suite may NAME the file to assert it was not written — a
   `Stat`, never an open); (b) clients are contract-only — every
   `cmd/<name>` other than `zbotd` — today `agent-jk/cmd/zbot` — imports
   the daemon only through `daemon/apiclient/…` (the generated client and
   its `sse` decoder, any file) and, in `_test.go` files only,
   `daemon/apiconformance` (the suite the client's tests run); the cmd's
   own subtree is allowed; the
   plugin zone is included (`alaya`, `distiller` own data under `~/.zbot/`
   too). The match is on the import TOKEN, so a trailing comment naming an
   allowed package cannot hide a violation. Three path-anchored greps;
   comments that do not quote the name, and generated type names, cannot
   match. **[gate]**
   *Why:* "same behavior" across web, desktop, CLI and future A2A peers
   is a property of there being one implementation; the gate is "one
   process owns `~/.zbot/`" made mechanical for every `cmd/` (the one-shot
   `tools/` mains are out of scope by 1.1/4.1). The general dependency graph
   (the root `AGENTS.md`'s Repository Map) stays the reviewer's — a tier table would rot.
   In the new tree (09) the rule is a GATE ROW for the CLI,
   `agent-jk/cmd/zbot`: its PRODUCTION closure under `zbot/` names the
   generated client (`zbot/daemon/apiclient`) and itself — never a shard,
   never the server (`scripts/gates.sh` rule 5.5; an empty
   measurement fails; a planted shard import fails by name). The test
   closure may add `daemon/apiconformance`, the fixture that drives a
   daemon through the same client.

5.6 The client conformance suite (`daemon/apiconformance`) is opt-in
   (`ZBOT_CONFORMANCE=1`, `task test:conformance` / `:product` /
   `:product-hand`, inside `task verify`): it builds the real daemon, the
   real product and the real hand product (23) with
   cgo and starts each in a throwaway home, so a plain `go test ./...`
   must never pay for it (the suite decides in `TestMain`, before any
   build).
   Every manifest id has a Go scenario; every id that lists the web client
   is tagged `@scenario:<id>` in a Playwright title
   (`agent-jk/ui/tests/unit/conformance-coverage.test.ts`). **[test]** (both
   sides fail on an uncovered id)
   *Why:* "same behavior" across clients is a property of every adapter
   passing the same scenarios, not of them reading the same spec.

5.7 The retired capability names "chitta" and "khosha" (renamed to
   Alaya — rename-chitta-khosha, rename-khosha-alaya) live only in the
   renames' own seams: the legacy directories, the legacy meta table and
   the former config keys they migrate, their tests, the rule texts, the
   archives and the dated records, and the comments that point at
   archived change names. **[gate]**
   (`scripts/gates.sh` rule 5.7 greps tracked AND untracked files
   for either name minus an explicit allow-list — a new mention needs a
   deliberate entry — and also fails on the mangled change name a blanket
   replace leaves behind, `rename-chitta-alaya`, anywhere outside the
   archives, the renaming change, the rule texts and the handoff.)
   *Why:* a rename that silently leaves the old name in a user-facing
   string, a config key or a doc is not a rename; the allow-list keeps the
   exceptions visible instead of scattering them.

5.8 No symlink is tracked. A directory ignore pattern (`node_modules/`,
   `third_party/`) does not match a symlink of that name, so a worktree's
   convenience link can be swept in by `git add -A` — and a merge then
   replaces the real, ignored directory in the operator's checkout with it
   (13: `agent-jk/ui/node_modules`, the main checkout's install lost to the
   pnpm store's mercy). The repo needs no tracked symlinks. **[gate]**
   (`scripts/gates.sh` rule 5.8 fails on any index entry of mode 120000.)

6. Unit boundaries (the zh + shards + engines + daemon + agent-jk taxonomy —
   `docs/architecture/goal-repository-layout.md`). `zh/` imports nothing
   outside itself; a shard imports `zh/` and itself, never another shard,
   never an engine (`zbot/engine/…`), never `agent-jk/`; nothing imports
   `agent-jk/`; an engine is not a capability (18) and lives under
   `engines/`, each its own module. The composition root
   (the composition roots — `agent-jk/main.go` and `daemon/cmd/zbotd`, both
   over `daemon/boot`) is the one place that names shards and the daemon. **[gate]**
   (`scripts/gates.sh` rule 6 walks each unit's `go list -deps`
   closure, so a reach through an intermediary counts. **6.4** (06): the
   daemon (`daemon/`) is a composer — it imports `zh/`, `shards/`,
   `engines/` and third-party libraries, and nothing below it may reach
   `zbot/daemon`; it is neither zh (chi/oapi-codegen are third-party) nor
   a shard (it names the kernel, the shards and — alone outside
   `engines/` — an engine's concrete type, asserted once per recipe). **6.3** (08): the product
   (`agent-jk/`) composes zh, shards, engines and the daemon; nothing
   below it may reach `zbot/agent-jk` (go list closure AND the raw import
   literal), and its own closure names only those five — enforced, plant-falsified
   both ways. **6.5** (11): the window
   (`desktop/`) is a client, never a composer — it launches the product
   binary and talks to the daemon only through the generated client: its
   closure names exactly itself and `zbot/daemon/apiclient`, and nothing
   reaches `zbot/desktop`; measured under the production tag (its `main.go`
   is `!nogui` and imports Wails), enforced both ways, plant-falsified.
   `task build:desktop` builds it beside the product; `task test:desktop`
   proves the process manager against a fake product and the real one.
   **6.6** (18): an engine (`engines/<name>`, each its own module) is a
   chess engine behind one protocol — `zh/domain.AgentEngine`: it imports
   `zh/`, every shard and itself, never the daemon, a product or another
   engine, and only engines import Eino (5.1); no shard imports an engine
   (6.2 refuses it by name). The composition root mounts an engine on the
   plate's `domain.AgentEngine` slot and is the one code outside `engines/`
   that asserts the concrete type. Enforced per engine in `ENFORCED_ENGINES`
   (`eino einohand`) by the same two lines as a shard, its closure allowed
   `zh`, `zbot/shard/*` and itself — plant-falsified, as is 5.1's path.
   Since 23 the daemon comes in two builds (`-tags einohand` is the second):
   the gate compiles both and checks each build's dependency closure
   carries ONE engine — the default's never reaches `zbot/engine/einohand`,
   the hand build's never reaches `zbot/engine/eino` — with a positive
   control (a closure that found no engine measured nothing).
   For the REBUILT tree
   the rule is **enforced, not advisory**, per shard in `ENFORCED_SHARDS`
   (`tools memory engine`): two lines — `GOWORK=off go vet` (a shard that
   cannot resolve its own imports fails) and a captured `go list -deps
   -test` that names any `zbot/` path outside `zh` and the shard (so a
   cross-shard import that resolves still fails, by name). Both lines are
   plant-falsified; since 10 every shard is ENFORCED, and since 18 every
   engine.)
   *Why:* the 24-package flat namespace had three kinds of package and no
   rule between them; a piece imported compose from one root and its
   capability from another. The rule is what makes "shard" mean something
   a compiler can check.

7. Hygiene is a ratchet. EVERY row measures the whole tree (`zh/`,
   `shards/`, `engines/`, `daemon/`, `agent-jk/`, `desktop/`) and fails closed — a module it
   cannot find, a tool that did not run, a measurement it cannot take is
   a FAIL, never a zero (10's review found the deadcode row fail-open and
   the lint "debt" was golangci's per-linter cap). These numbers may not
   grow above the baselines recorded in `scripts/hygiene-gates.sh`:
   unreachable functions (`deadcode -test` over the tree, measured from the
   workspace root because a caller in another module is invisible from
   inside one; the window from its own module, without `-test`, because a
   Wails test-only dependency does not type-check here —
   zh alone reports 72 false hits; its output is FILE paths. Allow classes
   by NAME only: test doubles, and the dispatch-only `.Def` methods that
   satisfy `domain.Tool` by delegation — today exactly one,
   `readFileTool.Def`, and the gate fails if that line ever stops
   appearing. A name nothing calls is deleted, never allowlisted), files
   over the LOC budget without a grandfather (the list is rule 1.1's in
   `scripts/gates.sh`, read not copied), `nolint` directives,
   TODO/FIXME/HACK markers, `Deprecated:` markers, `panic(` outside
   main/test/generated (every `package main` by its real path — `*/cmd/*`,
   the product's and the window's root main files — plus the `daemon/boot`
   recipe), named `any` fields (type-erased seams), and
   `golangci-lint` findings over every module (the repo-root config;
   0 since 10 — the 93-finding exported-comment debt in `zh/domain` was
   paid then). **[gate]**
   (`scripts/hygiene-gates.sh`, run by `task hygiene` inside `task verify`.)
   A baseline only moves down, and only in the same commit that pays the
   debt — the diff is the record. A metric that cannot measure is a
   failure, never a zero: a missing linter or a loop over zero modules
   fails the gate (both plant-falsified with 05 — the third fail-open
   gate this repo has had, after 03's `$0` and 04's allowlist regex).
   *Why:* structure rots from the inside. `unused` sees package-level
   dead symbols but not exported ones nothing calls (453 in the engine
   alone); 110 suppressed warnings are 110 debts a reviewer must
   re-justify. Absolute targets go stale; "never worse than today" does
   not.

## Characterization tests as rule enforcement

Where current behavior is buggy but its fix is out of scope (F-15, F-23, F-24,
F-30), the rule is a **characterization test that pins the bug** plus a ledger
entry in the owning follow-up — never a silent comment. When the follow-up
lands, the test flips to assert the fixed semantics. Current pinned-bug tests:
`chat/emit_test.go`, `engines/eino/adapter_test.go` (detach + overlap),
`recalleval` vector-insensitivity.
