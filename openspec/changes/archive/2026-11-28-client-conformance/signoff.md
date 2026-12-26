# Signoff — client-conformance

## 1. What shipped
- `backend/internal/apiclient` — the generated Go client (`models: true,
  client: true`; 15,145 lines, 80 typed methods; `gen_test.go` drives
  health + a preferences GET/PUT pair incl. a typed 409 against
  `httptest`; `AGENTS.md`). `Taskfile.yml` `codegen` runs it;
  `gen_hash` + a missing-file check cover it; rule 1.1 excludes it by path.
- `api-contract` gains "Preferences endpoints" (7 scenarios, each checked
  against the handler); `desktop-shell` keeps the shell's half.
- Rule 5.5 (three path-anchored greps) + rule 1.1/5.3 text in go-rules;
  `backend/AGENTS.md` (graph, "Clients Are Contract-Only", "The
  Second-Client Test", the composition-root sentences amended); root
  `AGENTS.md` rule 1 names `config/{prompts,mcps,providers,schedules}` +
  `ui.yaml` + `ui.epoch`; `docs/development/ui-preferences.md` "Who reads
  the file".

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 5 P1 / 16 P2 → plan fixed before apply.
- DoD (implementation): 0 P0/P1, 5 P2 → all fixed (5.5a excludes the
  generated client; 5.5b catches one-line aliased and dot imports —
  re-proven; comment and Why reworded; verification outputs recorded).

## 3. Test evidence
`go test -race ./internal/apiclient/` ok; negative tests for 5.5a/5.5a′/5.5b
(two runs, findings.md); `openspec validate --strict` valid.

## 4. Verification
`task verify` with the dev stack stopped, no `CONTRACT_CHANGE`
(`contracts/openapi.yaml` untouched), 2026-11-28 19:19: gates OK; codegen
(regenerates both Go bindings, zero drift); vet + gofmt; golangci 0 issues;
Go suite under `-race`; budget **30.4 s** at the 32 s line; chitta
LadybugDB; build; svelte-check 0 errors; vite build; `pnpm test` 59 unit +
178 Playwright (both changes' tests). Exit 0. Stack restarted after.

## 5. Archive + audit
`openspec archive client-conformance -y`; `api-contract` +1 requirement;
`desktop-shell` MODIFIED (same header, three scenarios verbatim, one
re-worded; the daemon half → `api-contract` — the table in findings.md);
`openspec validate --specs` passes.

## 6. Accepted limitations
- The generated models exist twice (`apigen`, `apiclient`) — one contract,
  one task, one gate; unification is a follow-up if it ever bites.
- Rule 5.5b is vacuous until `cmd/zbot` exists (by design; the negative
  tests prove it bites). The one-shot `tools/` mains are out of scope by
  1.1/4.1 (pre-existing).
- The client conformance suite is the CLI change's first task; its first
  inputs are `client.ts`'s `MutationFailure` / `ModelsFailureReason`.
