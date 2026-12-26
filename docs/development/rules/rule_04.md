---
id: docs.development.rules.rule_04
title: Never blank-discard an error
type: rule
area: development
status: active
summary: Never blank-discard an error ( = f()) outside test doubles — if a failure is deliberately tolerated, the discard matches a documented exclusion class in golangci.yml.
tags: [rules, errors]
updated: 2026-12-23
rule_id: "2.1"
legacy_path: docs/ENGINEERING_RULES.md
---
# Never blank-discard an error

Never blank-discard an error (`_ = f()`) outside test doubles — if a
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
