# Acceptance — 14-chat-memory-tools

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`.

- [ ] **AC1 — The chat plane offers the memory tools, by test.** The guard
  runs and passes.

```bash
( cd daemon && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestChatPlaneOffersThePersonasMemoryTools' ./boot/ >/tmp/chatmem.log 2>&1 && grep -q '^--- PASS: TestChatPlaneOffersThePersonasMemoryTools' /tmp/chatmem.log ) && echo "AC1 MET"
```

- [ ] **AC2 — And a remember through the chat plane stores a record.**

```bash
( cd daemon && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestChatRememberStoresARecord' ./boot/ >/tmp/chatmem2.log 2>&1 && grep -q '^--- PASS: TestChatRememberStoresARecord' /tmp/chatmem2.log ) && echo "AC2 MET"
```

- [ ] **AC3 — The wiring is in the plane, not just the test.** The chat
  plane's roster function names the memory system.

```bash
grep -q 'ToolProvider' daemon/boot/chatplane.go && grep -q 'alaya' daemon/boot/chatplane.go && echo "AC3 MET"
```

- [ ] **AC4 — The spec and the record say so.** The delta validates; the
  boot AGENTS.md names the roster; every spec validates.

```bash
( export PATH="$HOME/go/bin:$PATH"; openspec validate 14-chat-memory-tools 2>&1 | grep -q 'is valid' ) && grep -q 'memory tools' daemon/boot/AGENTS.md \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate --all 2>&1 | grep -q ' 0 failed' ) && echo "AC4 MET"
```

- [ ] **AC5 — The tree is green with it.** `task verify` passes with the new
  tests inside.

```bash
( task verify >/dev/null 2>&1 ) && echo "AC5 MET"
```

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
( cd daemon && go test -count=1 -v -run 'TestChatPlaneOffersThePersonasMemoryTools' ./boot/ >/tmp/chatmem.log 2>&1 && grep -q '^--- PASS: TestChatPlaneOffersThePersonasMemoryTools' /tmp/chatmem.log ) && \
( cd daemon && go test -count=1 -v -run 'TestChatRememberStoresARecord' ./boot/ >/tmp/chatmem2.log 2>&1 && grep -q '^--- PASS: TestChatRememberStoresARecord' /tmp/chatmem2.log ) && \
grep -q 'ToolProvider' daemon/boot/chatplane.go && grep -q 'alaya' daemon/boot/chatplane.go && \
openspec validate 14-chat-memory-tools 2>&1 | grep -q 'is valid' && grep -q 'memory tools' daemon/boot/AGENTS.md && openspec validate --all 2>&1 | grep -q ' 0 failed' && \
( task verify >/dev/null 2>&1 ) && echo "ALL ACS MET"
```

## Verified to FAIL (2026-12-07, `main` @ `663476d`, before implementation)

AC1 and AC2 at the missing tests; AC3 at `ToolProvider` in chatplane.go;
AC4 at the AGENTS.md grep; AC5 passes on main today (it is the regression
check, not the fix) — the one-shot dies at its first line.
