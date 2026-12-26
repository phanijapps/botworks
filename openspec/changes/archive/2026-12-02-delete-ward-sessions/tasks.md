## 1. Delete ward sessions

- [x] 1.1 Update OpenAPI and regenerate clients, then implement atomic storage deletion and the session/run admission guard.
- [x] 1.2 Add shell confirmation and fallback via generated client. Test successful deletion, busy/protected sessions, rollback, and unchanged Quick Chat.
- [x] 1.3 Update product and storage guidance and run targeted checks.

## 2. Review and hardening

- [x] 2.1 Run read-only `zbot-reviewer` and fix every P0/P1 finding.
- [x] 2.2 Run `CONTRACT_CHANGE=1 task verify` green after fixes.
