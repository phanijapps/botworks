---
id: docs.development.rules.rule_05
title: I/O functions take ctx first
type: rule
area: development
status: active
summary: Any function doing I/O takes ctx context.Context as its first parameter; context.Background()/context.TODO() are allowed only in main, tests, and goroutine-worker tops.
tags: [rules, errors]
updated: 2026-12-23
rule_id: "2.2"
legacy_path: docs/ENGINEERING_RULES.md
---
# I/O functions take ctx first

Any function doing I/O takes `ctx context.Context` as its first parameter;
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
