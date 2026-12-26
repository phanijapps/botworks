# Findings — client-conformance

## G1 — adversarial review of the plan (zbot-reviewer, read-only, 2026-11-28)

Reviewed proposal / design / tasks / both deltas against
`oapi-codegen.yaml`, `Taskfile.yml`, `backend-gates.sh`, `go-rules.md`,
`backend/AGENTS.md`, the root `AGENTS.md`, `ui_preferences_handlers.go`,
`internal/uiprefs`, `contracts/openapi.yaml`, both synced specs. No P0.
Five P1 plan defects, fixed in the plan before apply; every P2
dispositioned.

| # | Sev | Finding (evidence) | Disposition |
|---|---|---|---|
| 1 | P1 | The delta asserted a 400 for an "unknown theme slug"; `uiprefs.go:35` validates the PATTERN `^[a-z][a-z0-9-]{0,40}$` only (`:197–198`), and the contract (`openapi.yaml:2587–2590`) says an unknown slug falls back to the default theme (D-P3) | **Fixed**: scenario "What a PUT refuses" says "outside the pattern"; an unknown well-formed slug is stored, catalog membership is the shell's fallback; audit row added (2.3) |
| 2 | P1 | The delta said "every PUT is refused" on a malformed counter; PUT never reads it (`handlers:72–134`); the contract's PUT 500 is "could not be written" only | **Fixed**: "PUTs are judged only against the last accepted write — they never read or rewrite the counter" (the shell saves nothing because its GET gave it no epoch) |
| 3 | P1 | The new `gen.go` fails rule 1.1 (500-LOC): the exclusion at `backend-gates.sh:79` covers only `apigen`; `go-rules.md:22` likewise | **Fixed**: 1.1 excludes `./internal/apiclient/*` BY PATH (15,145 lines measured); go-rules 1.1 names both; task 3.3 |
| 4 | P1 | `backend/AGENTS.md:53, :60–61` say `cmd/zbot` wires everything / imports `server` and below — the client rule would contradict its own file | **Fixed**: task 3.4 amends both sentences and the ASCII graph in the same edit |
| 5 | P1 | 5.5b matched only `"zbot/backend/internal/` — `backend/chitta` (the LadybugDB under `~/.zbot/data/chitta/`, `AGENTS.md:37–39`) and `distiller` live OUTSIDE `internal/`; a CLI importing `chitta` bypasses the daemon and passes | **Fixed**: the rule matches any `"zbot/backend/` import, allow-listing only `internal/apiclient` and the cmd's own subtree; a `chitta` probe joins the negative tests (3.2) |
| 6 | P2 | "GET answers the defaults with a warning" — the warning is a log line (`handlers:57`), a missing file logs nothing (`uiprefs.go:152–153`), "startup never fails" is not an endpoint behavior | Fixed: re-worded |
| 7 | P2 | "Never write on a read" imprecise — every GET writes `ui.epoch` (`uiprefs.go:129–130`) | Fixed: "never write the DOCUMENT on a read" (SHALL + proposal) |
| 8 | P2 | Counter scenario narrower than the code: unreadable (`uiprefs_test.go:230–239`) and unwritable (`openapi.yaml:1496`) also 500 | Fixed: "unreadable, malformed or unwritable" |
| 9 | P2 | "Two pages, no clock" stated an absolute with a documented hole (a hand-deleted counter, `uiprefs.go:112–116`) | Fixed: "while the counter file exists" + the hole stated as unsupported |
| 10 | P2 | Daemon behaviors the delta omitted: strict PUT decoding (unknown keys → 400, `handlers:92–98`), `null` only for `right_tab` (`:84–87`), missing epoch/seq → 400 (`:99–102`), validation precedes order (`:108–111` before `:121`), PUT 200 returns the pair / GET never carries `seq` (`:130–132`), 0600/0700 (`uiprefs.go:245, 258`) | Fixed: scenario "What a PUT refuses" + GET/PUT 200 clauses; file modes are the atomic-write scenario's business (not observable over the API) — left to `uiprefs`'s tests |
| 11 | P2 | Task 3.5's Verify would be false: `config/schedules/` is daemon-written (`registry/schedules.go:89–99`, `POST /api/schedules`) and absent from rule 1 (`AGENTS.md:26`; `config/resolve.go:15`) | Fixed: `schedules` joins the enumeration |
| 12 | P2 | design.md cited `server.go` as importing uiprefs — only `ui_preferences_handlers.go:16` + test do (`server.go:68` holds `uiPrefsDir`) | Fixed |
| 13 | P2 | `gen_hash` reads with `2>/dev/null`: a missing generated file hashes as nothing → no drift reported | Fixed: a `[[ -f ]]` check before the hash (task 3.3) |
| 14 | P2 | Gate wording: 5.5a must be PATH-anchored (a loose `grep -v uiprefs` matches the import string itself → vacuous); 5.5b's `*.go` includes `_test.go` (a CLI test cannot start `internal/server` in-process — say so); 5.5a as specified also bans `cmd/zbotd` (consistent with the graph — state it); a second grep for the literals `ui.yaml`/`ui.epoch` is the only mechanical proxy for "no agent surface" | All taken: the reviewer's exact greps are in tasks 3.1/3.2; the literals grep is 5.5a′; the `_test.go` consequence is written into `backend/AGENTS.md` (3.4) and go-rules 5.5 |
| 15 | P2 | D-C4 lands with known exceptions: `client.ts:20–31, 80–85` carries UI-usable derivations (`MutationFailure`, `ModelsFailureReason = … \| "unknown" \| "daemon"`) | Taken: recorded in design.md Context, task 3.4 and the handoff as the conformance suite's first inputs |
| 16 | P2 | Style: every `api-contract` title is endpoint-shaped | Taken: "Preferences endpoints" |

Reviewer's questions it could not run itself, answered by the parent
with command output: (1) the contract/codegen tree is clean (`git status
--porcelain` shows only the operator's `.gitignore`/`AGENTS.md` edits);
(2) `apigen/gen.go` = 4,951 lines; (3) the probe: `models: true, client:
true` → **15,145 lines, 80 `Client` methods**, imports only stdlib +
`oapi-codegen/runtime` (+ `runtime/types`); compiles and vets clean
inside the module (a scratch `internal/zzprobe`, removed; tree clean).

## Scenario audit for the archive (tasks 2.3) — nothing is lost

Original `desktop-shell` requirement "The daemon remembers the workspace
layout and appearance" (four scenarios) → its MODIFIED block and the
`api-contract` ADDED "Preferences endpoints":

| Original (desktop-shell) | Where it lives after archive |
|---|---|
| Scenario: Reload restores the workspace | desktop-shell — verbatim |
| Scenario: Offline keeps the defaults | desktop-shell — verbatim |
| Scenario: A broken file never blocks startup | desktop-shell — re-worded to the shell's view ("WHEN the daemon reports no preferences because the file is missing or cannot be parsed THEN the shell uses its defaults, and the next save replaces the file through the daemon"); the daemon's half → api-contract "A missing or unparseable file is no preferences" |
| Scenario: An action that races the load is kept | desktop-shell — verbatim |

Daemon behaviors that were only implied by the original requirement
text ("own … in one file … validate … atomically … missing or
unparseable = no preferences") and are now explicit in `api-contract`:
GET reserves an epoch and never writes the document · PUT outranks only
a greater order (409 `stale_write`) · two pages, no clock · what a PUT
refuses (strict decoding, validation precedes order, the slug is a
pattern — catalog membership is the shell's fallback, D-P3) · a missing
or unparseable file is no preferences · an unreadable, malformed or
unwritable counter is a 500, never a reset (PUTs never read the counter)
· no agent surface. Each was checked against
`ui_preferences_handlers.go` (`:84` rejectNulls → `:93`
DisallowUnknownFields → `:100` epoch/seq required → `:108` Validate →
`:121` IsStale) and `uiprefs.go:35, :201` (the slug pattern).

Negative tests (tasks 3.1/3.2), one run with all five planted:
`rule 5.5a: internal/uiprefs imported outside internal/server:
./internal/tools/zz_probe_neg.go` · `rule 5.5a: a preferences file name
outside internal/{uiprefs,server}: ./internal/engine/zz_probe_neg.go:3`
· `rule 5.5b: cmd/zz-probe imports the backend module outside
internal/apiclient at cmd/zz-probe/main.go:4` (chitta) `:6` (config)
`:7` (server) — and NOT `:5` (`internal/apiclient`) or `:8` (the cmd's
own subtree). Reverted; `task gates:backend` → OK.

## DoD review (zbot-reviewer, 2026-11-28) — no P0/P1, five P2s

| # | Finding | Disposition |
|---|---|---|
| 1 | The literals grep did not exclude the generated client (its doc comment quotes `ui.yaml` from the contract) — passed by wording luck | Fixed: both 5.5a filters exclude `internal/(server\|uiprefs\|apiclient)/` |
| 2 | 5.5b's regex missed one-line aliased (`import cfg "zbot/…"`) and dot imports | Fixed: `^\s*((import\s+)?([A-Za-z_][A-Za-z0-9_]*\|[._])\s+)?"zbot/backend/`; re-proven below |
| 3 | "comments cannot match" over-stated for the literals grep | Reworded (script + go-rules): comments that do not quote the name |
| 4 | 5.5's Why over-claimed scope (`tools/embed-setup` imports chitta; out of every gate by 1.1/4.1) | Reworded: "for every cmd/ (the one-shot tools/ mains are out of scope by 1.1/4.1)" |
| 5 | Three [x] tasks lacked recorded verification | Recorded below |

Verification outputs (tasks 1.2, 2.1/2.2):

```
$ go test -race -count=1 ./internal/apiclient/
ok  	zbot/backend/internal/apiclient	1.040s
$ openspec validate client-conformance --strict
Change 'client-conformance' is valid
$ task test:backend (-race) → exit 0; task lint:backend → 0 issues (/tmp/cc-backend-checks.log)
```

Negative tests, second run (the widened 5.5b regex): a probe with\ncase 4 (one-line aliased config), 5 (chitta), 6 (dot-imported distiller)\nflagged; line 7 (`internal/apiclient`) not. Reverted; gates OK.
