# Acceptance — 15-capability-advertisement

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`.

- [x] **AC1 — The seam exists and stays pure.** `zh/domain` carries the
  capability types; its purity tests pass.

```bash
[ -f zh/domain/capability.go ] && grep -q 'type Capability struct' zh/domain/capability.go && grep -q 'type CapabilityRegistry' zh/domain/capability.go \
&& ( cd zh && GOWORK=off go test -count=1 ./domain/ >/dev/null 2>&1 ) && echo "AC1 MET"
```

- [x] **AC2 — The four providers publish, from their own shards.** A
  boot-level test reads the mounted product's registry.

```bash
( cd daemon && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestMountPublishesEveryCapability' ./boot/ >/tmp/caps.log 2>&1 && grep -q '^--- PASS: TestMountPublishesEveryCapability' /tmp/caps.log ) && echo "AC2 MET"
```

- [x] **AC3 — Advertised equals offered, and chat can remember.** The
  structural test over both planes, and 14's floor.

```bash
( cd daemon && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestAdvertisedEqualsOffered|TestChatRememberStoresARecord' ./boot/ >/tmp/caps2.log 2>&1 && grep -q '^--- PASS: TestAdvertisedEqualsOffered' /tmp/caps2.log && grep -q '^--- PASS: TestChatRememberStoresARecord' /tmp/caps2.log ) && echo "AC3 MET"
```

- [x] **AC4 — The root names no list; the seed file lists no tools.**

```bash
! grep -q 'alayaTools' daemon/boot/boot.go && ! grep -q 'domain.Multi(tools.BuiltinProvider{}' daemon/boot/boot.go \
&& ! grep -q 'memory_remember' shards/engine/config/seedassets/prompts/tools.md && echo "AC4 MET"
```

- [x] **AC5 — The record.** Specs validate; the AGENTS.md files say the
  root mounts pieces, not lists; `task verify` is green with the new tests
  inside.

```bash
grep -q 'not lists\|not tool lists' daemon/boot/AGENTS.md && grep -q 'capabilit' zh/domain/AGENTS.md \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate 15-capability-advertisement 2>&1 | grep -q 'is valid' ) \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate --all 2>&1 | grep -q ' 0 failed' ) \
&& ( task verify >/dev/null 2>&1 ) && echo "AC5 MET"
```

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
[ -f zh/domain/capability.go ] && grep -q 'type Capability struct' zh/domain/capability.go && grep -q 'type CapabilityRegistry' zh/domain/capability.go && ( cd zh && go test -count=1 ./domain/ >/dev/null 2>&1 ) && \
( cd daemon && go test -count=1 -v -run 'TestMountPublishesEveryCapability' ./boot/ >/tmp/caps.log 2>&1 && grep -q '^--- PASS: TestMountPublishesEveryCapability' /tmp/caps.log ) && \
( cd daemon && go test -count=1 -v -run 'TestAdvertisedEqualsOffered|TestChatRememberStoresARecord' ./boot/ >/tmp/caps2.log 2>&1 && grep -q '^--- PASS: TestAdvertisedEqualsOffered' /tmp/caps2.log && grep -q '^--- PASS: TestChatRememberStoresARecord' /tmp/caps2.log ) && \
! grep -q 'alayaTools' daemon/boot/boot.go && ! grep -q 'domain.Multi(tools.BuiltinProvider{}' daemon/boot/boot.go && ! grep -q 'memory_remember' shards/engine/config/seedassets/prompts/tools.md && \
grep -q 'not lists\|not tool lists' daemon/boot/AGENTS.md && grep -q 'capabilit' zh/domain/AGENTS.md && openspec validate 15-capability-advertisement 2>&1 | grep -q 'is valid' && openspec validate --all 2>&1 | grep -q ' 0 failed' && \
( task verify >/dev/null 2>&1 ) && echo "ALL ACS MET"
```

## Verified to FAIL (2026-12-07, `main` @ `914a142`, before implementation)

AC1 at the missing file; AC2 and AC3 at the missing tests; AC4 at
`alayaTools` in `boot.go` and `memory_remember` in the seed file; AC5 at
the docs grep. The one-shot dies at its first line.
