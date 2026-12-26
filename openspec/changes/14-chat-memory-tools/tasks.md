# Tasks

One wiring gap, closed with its guard. Per commit: the daemon green; the
oracle is the suite that ties the persona's promise to the chat's roster.

## 1. The roster

- [ ] 1.1 Worktree.
- [ ] 1.2 `wireChatToolPlane` takes `*alaya.System` and appends its tool
  provider (`Source: agent`, `AgentID: "chat"`); `boot.go` passes it.
- [ ] 1.3 The guard: a `daemon/boot` test that every alaya tool the
  persona's Tools section names is in the chat exchange's offered tools,
  and that a `memory_remember` dispatched through the chat plane stores a
  record (the fake driver).

## 2. The record

- [ ] 2.1 The `chat-modes` delta validated; `daemon/boot/AGENTS.md` notes
  the chat plane's roster; each AC verified to FAIL first; the one-shot
  prints `ALL ACS MET`.

## 3. Review and hardening

- [ ] 3.1 Read-only `zbot-reviewer` over the change scope; every P0/P1
  fixed, each finding re-verified by running.
- [ ] 3.2 `task verify` green after the fixes.
