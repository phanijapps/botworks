# Findings — ui-preferences (research, 2026-11-28)

One read-only lane on the current tree (`1e24edf`) — the daemon precedent
and the shell's stores — plus the constraint check.

## Lane A — what exists

| Finding (file:line) | Where it goes |
|---|---|
| The daemon already owns settings files this way: `distillation_handlers.go` — `distillationPath()` = `$ZBOT_HOME` (else `~/.zbot`) + `config/distillation.json`; GET reads fresh (a missing file → defaults), PUT decodes the generated `apigen.DistillationSettings`, validates against the configured providers, writes temp + `rename`; tests over `t.TempDir()` as the home with `httptest` (`distillation_handlers_test.go:17–55`) | the pattern to copy for `ui.yaml` |
| The contract style for such a pair: `/api/distillation` — `get` 200 schema, `put` requestBody + 200 + 400 `Error` (`contracts/openapi.yaml:1451–1481`); schemas are `additionalProperties: false` with `maxLength`/`enum` (`DistillationSettings:2425`) | the `UiPreferences` schema |
| The server's guard (`guard.go`, `server/AGENTS.md`): mutations need a JSON content type and a same-host Origin on the loopback bind — inherited by every new PUT | nothing to add |
| The frontend client wraps `fetch` around the generated types (`client.ts:951–966` for distillation: typed GET/PUT helpers that throw on `!res.ok`) | two more helpers, returning `null` on failure |
| The shell's preference stores: `layout.svelte.ts` (`left.{mode,lastShown,width}`, `right.{mode,width,tab}`; `expandedSteps`/`autoOpened` are view state) and `appearance.svelte.ts` (`theme`, `scheme`) — plain `$state` with setters, defaults 260/48/320/Graphite/System | `load()` / `snapshot()` per store |
| The measured viewport lives in `layout.setViewport` → `viewportW` → `$derived` widths only (workspace-panels rule) | the PUT body must never carry it (a test) |
| e2e contracts to keep: `shell.spec.ts` "offline shell … no persistence" asserts `localStorage/sessionStorage/indexedDB/cookies` empty — the shell still writes no browser storage | unchanged |
| Specs to re-word: desktop-shell "Offline preview" ("reloading resets UI state and no … storage … written"), "Theme preview" ("without a network request or persistent write"); workspace-themes' "A theme applies everywhere without persistence" ("until a daemon-owned preference exists") | D-P6 |

## Lane B — constraints

| Finding | Disposition |
|---|---|
| Constitution: all persistent state under `~/.zbot`; contract-first; `CONTRACT_CHANGE=1` + `task codegen` before handlers | design §contract; tasks 1.1 → 1.3 |
| Local-first: no cloud, no remote state | a local file only |
| Channel-agnostic core: `internal/uiprefs` imports nothing above `domain`-level concerns (it needs only `os`/`yaml`); the handler imports `uiprefs` + `apigen` | go-rules dependency graph holds |
| Eventbus: a preference write is not an agent step/tool call/compaction — no emission obligation (and the server package is not an engine seam) | none |
| Backend engineering gates (`scripts/backend-gates.sh`): 500-LOC files, banned generic names, `ctx-ok:` markers on contexts, the test floor, AGENTS.md per package | `internal/uiprefs/AGENTS.md`; handlers small |
| The e2e suite runs with the daemon mocked; "reload restores" needs a stateful mock (a PUT stores, the next GET returns it) | tasks 2.2 |
| Decision-identity residual (workspace-panels signoff §6): the state response does not name its terminal event → the client orders by event time with a 500 ms grace | D-P5 folds `SessionState.intent_analysis_event` into this contract pass |

## Not researched

No web lane: the pattern (a daemon-owned preferences file behind a typed
GET/PUT) is the repo's own; YAML/atomic-write mechanics are standard.

## G1 — phase gate (zbot-reviewer: terra on the contract/daemon/ordering, sol on the shell, 2026-11-28): NEEDS-FIXES → fixed

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F1 | P1 | both | A pending debounced save was not cancelled when the user returned to the confirmed state — the intermediate document was sent, and a reload restored the opposite of the final choice. | The save effect cancels the timer and the pending document when the snapshot equals `lastSynced`. Spec "a change undone before the debounce fires is never sent". |
| F2 | P1 | both | The pagehide flush lost its keepalive behind a PUT in flight (it was queued as an ordinary PUT). | The pagehide path aborts the in-flight PUT and sends the newest document as keepalive regardless; `putUiPreferences` takes an `AbortSignal`. Spec: a held PUT, a change, pagehide → the flush is keepalive (counted by the page stub), the held PUT aborted, the final PUT carries the current state. |
| F3 | P1 | both | "At default" ≠ "untouched": a user action returned to its default before the load answered (right panel opened then closed; a theme chosen then reset) was overwritten by the stored value. | Explicit `touched` sets in both stores, marked by every setter and transition (`setRightMode`/`setRightTab` added; ContextPanel uses `setRightTab`); `restore()` writes only untouched fields. Spec: the race test now reverses two actions and asserts both are kept — and saved. |
| F4 | P2 | terra | `Date.parse` loses the daemon's nanoseconds: two decisions in one millisecond compared equal. | `entities/timeline-event/stamps.ts` (ms + ns within the ms, compare/parse; 3 unit tests); the entity orders by stamps. Spec: within one millisecond a 789-ns-newer decision lands and a 1-ns-older replay is rejected. |
| F5 | P2 | terra | The PUT decoded leniently: unknown keys (at any depth), top-level `null` and trailing JSON were accepted despite `additionalProperties: false`. | `DisallowUnknownFields`, decode into a pointer (`null` → 400), `dec.More()` → 400; handler tests for unknown root/nested keys, `null`, trailing value. |
| F6 | P2 | sol | The shared fixture protected only the fixture `page`; an auxiliary page (`context.newPage()` in intent-analysis.spec) had no stub or fallback. | The stub is a context-level init script and the fallback daemon a context route (page routes still win). |
| F7 | P2 | sol | The failed-PUT test could pass before any failed PUT occurred (polled an already-satisfied count, waited less than the debounce). | Waits for the failed PUT to be sent (count) and 600 ms for the 500 to be handled, then asserts the in-memory preference and no error surface; the body carries the current state. |
| F8 | P2 | sol | Unused coordinator API (`saveNow`, the `settled` getter, the `Preferences` type) and stale comments (a normalising-PUT claim that was not true; the appearance header saying persistence was pending). | Removed / rewritten. |

### G1 round 2 (both reviewers)

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F9 | P1 | both | A reversal while a PUT was in flight was lost: the effect compared to the confirmed document, cancelled the pending reversal, and the in-flight PUT then committed the document the user had undone. | The effect compares to the IN-FLIGHT document while one is outstanding; `send()` drains a reversal after the PUT completes. Spec: held PUT (rail) → toggle back (expanded) → release → the daemon ends on `expanded`, two PUTs. |
| F10 | P1 | terra | Aborting an in-flight PUT does not undo a write the daemon already received; the older document could commit after the pagehide flush. | D-P1 amended (design.md "Amendment at implementation"): `saved_at` on every PUT (required; 400 otherwise), the daemon rejects an older document than the stored one with 409 `stale_write` (`uiprefs.IsStale`, nanosecond precision; a stored file without a stamp never blocks). Handler test: the newer document lands, the older (1 µs apart) is 409 and the file keeps the newer; an equal stamp is accepted. Contract + codegen regenerated (`CONTRACT_CHANGE=1`). |
| F11 | P2 | both | The "debounce" was a throttle (a fixed window from the FIRST change). | Trailing: every change restarts the 400 ms window. Spec: three toggles 250 ms apart → one PUT, after the last. |
| F12 | P2 | terra | Strict decoding still accepted some trailing invalid JSON. | `dec.More()` → 400 after a successful decode; a decode failure names the offending field where the decoder can (`parsing time "yesterday"`). |

### G1 round 3 (both reviewers)

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F13 | P1 | both | Pagehide dropped a reversal to the CONFIRMED state behind an in-flight PUT (compared to `lastSynced`, not to the in-flight document). | The pagehide path flushes whenever the snapshot differs from the in-flight document, confirmed or not. Spec "pagehide with a PUT in flight flushes a reversal to the confirmed state too". |
| F14 | P1 | both | The daemon's stale check and save were not one critical section: two handlers could both pass `IsStale` and commit out of order. | `uiPrefsMu` serializes load → compare → save; `TestUIPreferencesConcurrentPutsKeepTheNewest` fires 12 concurrent PUTs per round × 20 rounds and asserts the file ends on the newest stamp and value. |
| F15 | P1 | terra / P2 sol | `toISOString()` stamps have millisecond precision and follow the wall clock: equal stamps within a ms, older after a rollback. | `app/preference-stamp.ts`: strictly increasing (`max(now, previous + 1 ms)`), seeded from the daemon's stored `saved_at` on load (2 unit tests: same-ms sends, clock rollback, reload seed). Spec asserts consecutive PUTs' stamps strictly increase. |
| F16 | P2 | sol | `lastSynced` was stored stamped while snapshots are unstamped — a redundant PUT when returning to the confirmed state. | `lastSynced` stores the unstamped document; the in-flight document is kept unstamped for comparison. |
| F17 | P2 | terra | Trailing closing delimiters (`} }`) still passed `dec.More()`. | The whole body is read (64 KiB limit) and `json.Valid` requires exactly one value; a strict decoder (`DisallowUnknownFields`) decodes the PUT type; `saved_at` is checked by name first (400 naming it); tests for `} }`, `]`, two objects, absent `saved_at`, too large. |
| F18 | P2 | terra | `saved_at` was optional in the schema although required on PUT. | The PUT requestBody is `allOf: [UiPreferences, {required: [saved_at]}]` — the generated Go/TS PUT types require it; a zero time (absent) → 400. Contract + clients regenerated (`CONTRACT_CHANGE=1`). |

### G1 round 4 (both reviewers)

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F19 | P1 | terra | Cross-page: the previous page's keepalive flush (outstanding across the reload) could carry a stamp AHEAD of the new page's writes after a clock rollback, and overtake them. | Within the normal clock, the new page's `now`-seeded stamps are always later than any earlier page's (proved by construction); after a rollback, the daemon refuses stamps more than a minute ahead of its clock (`uiprefs.IsFuture`, 400 naming `saved_at`), so a page that ran ahead cannot overtake the page loaded after the correction. Residual (documented in the design amendment): a correction under a minute plus an uncommitted flush at reload — one preference, re-saved on the next change. |
| F20 | P2 | both | The generated TS PUT type was `UiPreferences & Record<string, never>` (unusable) and the wrapper took the GET shape (`saved_at` optional). | The `allOf` branch declares the property → `UiPreferences & { saved_at: string }`; `putUiPreferences` takes the generated operation body (`operations["putUiPreferences"]["requestBody"]…`); `shared/api/preferences-types.ts` is a compile-time check (a `@ts-expect-error` on an unstamped PUT — svelte-check fails if it ever becomes accepted). |
| F21 | P2 | terra | Go's decoder reads an explicit `null` for a non-nullable field as "absent" (`{"layout":{"left_mode":null}}` accepted). | `rejectNulls` walks the document before mapping: `null` is refused everywhere but `right_tab`; handler tests for null layout/appearance/scalars. |

### G1 round 5 (both reviewers)

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F22 | P1 | terra / P2 sol | After a clock correction the STORED stamp is itself in the future: a client seeded from it would be rejected as "future" on every send, and one seeded from the clock would be "stale" — saving disabled until the clock caught up. | Symmetric rule: a stored stamp more than the tolerance ahead of the daemon's clock is not an ordering point (`IsStale(current, incoming, now)`); the client seeds from `min(stored, now)` and stamps its first send 20 ms ahead of the clock (`FIRST_SEND_MARGIN_MS`). Tests: `TestIsStale` (a future stored stamp never makes an incoming document stale); a handler test writes a future-stamped file directly and shows the next write lands; `preference-stamp.test.ts` (seed ahead of the clock → the first send is stamped from the clock). |
| F23 | P2 | terra | The cross-page residual was described as clock-only; a previous page's same-millisecond sends can also run a few ms ahead. | The 20 ms first-send margin covers that drift; the design amendment's residual wording now states the exact conditions (flush uncommitted at the next page's read AND stamped at or above its first send) and names the airtight alternative (a daemon-issued generation — a contract change beyond D-P1). |

### G1 rounds 4–6 → the clock-free write order (D-P1 amended)

| ID | Sev | Reviewer | Finding | Disposition |
|---|---|---|---|---|
| F24 | P1 | terra | A future-stamp guard + a stored stamp ahead of the clock: every combination (seeded from the stored stamp → "future"; seeded from the clock → "stale"; a correction under the tolerance; a correction while the page stays open) disabled saving for up to the size of the correction. | **Root cause: a wall clock cannot define "last".** Replaced by a clock-free protocol in the contract: GET reserves the page a monotonic `epoch` (persisted counter); PUT carries `(epoch, seq)` with a per-page strictly increasing `seq`; the daemon accepts only a pair greater than the last accepted one (409 `stale_write`), serialized. A page's own writes keep their order; a page loaded later always outranks an older page; no clock is read anywhere. Tests: `TestWriteOrder` (older page with a higher seq, same page older/equal/next seq, newer page seq 1, nothing accepted yet, `ReserveEpoch` monotonic over counter and accepted epoch), the handler "overlapping writes commit in (epoch, seq) order" (incl. a retry of the same pair and an older page's high seq → 409; a newer page's first write → 200), `TestUIPreferencesConcurrentPutsKeepTheNewest` on pairs, the e2e mock with the same rule, and "a newer page outranks an older one whatever the clock" (two pages, epochs 1 and 2; the old page's late write is stale and the stored document stays the new page's). `saved_at`, `IsFuture`, `preference-stamp.ts` and their tests are gone. |

The design amendment and every doc (`docs/development/ui-preferences.md`, `backend/AGENTS.md`, `uiprefs/AGENTS.md`, `server/AGENTS.md`) describe the epoch/seq protocol; the residual is reduced to the two-windows-on-one-daemon case (the older window's saves are silently stale — single-window product).

### G1 round 7 (both reviewers)

| ID | Sev | Reviewer | Finding | Fix |
|---|---|---|---|---|
| F25 | P1 | both | GET loaded the document BEFORE taking the lock and then saved that stale copy with its reservation: two concurrent GETs could hand out the same epoch, and a GET could overwrite an accepted PUT (reopening the ordering hole). | GET never writes the document at all: the reservation counter lives in its own one-line file `config/ui.epoch` (`uiprefs.NextEpoch` = `max(counter, document.WriteEpoch) + 1`, written atomically), and the whole read → reserve → respond runs under `uiPrefsMu`. Tests: `TestNextEpoch` (monotonic over the counter and the last accepted epoch; a deleted counter never reuses a stored write's epoch; the document is never written), `TestUIPreferencesConcurrentGetsAndPuts` (50 concurrent GETs → 50 distinct epochs; 10 concurrent PUTs → the document holds the greatest pair), the handler "GET on a missing file … never writes the document" (no `ui.yaml` after two GETs; `ui.epoch` holds `2`). |
| F26 | P2 | terra | GET destructively rewrote a broken or hand-edited document (a parse error became `{epoch: 1}` on disk; a valid hand edit lost its comments and unknown keys on every read). | Same fix — the document is only ever written by PUT. Handler test "GET leaves a hand-edited or broken document exactly as the user left it" (comments + unknown key survive a read byte-for-byte; a broken file survives until the first PUT replaces it). |
| F27 | P2 | sol | The stateful e2e mock could roll its reservation counter backward (it derived the next epoch from the stored document's `epoch`). | The mock keeps the counter separately from the stored document (`state.epoch`), as the daemon does. |

| F28 | P2 | terra | `NextEpoch` treated every counter read error (and a malformed counter) as "absent" — a silent reset could re-hand a live page's reserved epoch. | A missing counter is the only fallback (to the document's last accepted epoch); an unreadable or malformed counter fails the reservation (500 from GET; the shell then runs on defaults and saves nothing) and is left as found. `TestNextEpoch`: malformed/negative/empty/unreadable counters → error, file untouched. |
| F29 | P2 | sol | Two docs still said a broken document is reported as `{}`. | Reworded (`docs/development/ui-preferences.md`, `uiprefs/AGENTS.md`, `server/AGENTS.md`): no stored preferences plus the reserved epoch; the document stays untouched until the next save. |
| F30 | P2 | terra | The unreadable-counter test could pass without exercising the read-error branch (a privileged runner bypasses mode 000; the leftover malformed content already fails). | The unreadable case is deterministic: a DIRECTORY at the counter path fails every read; the test checks the setup fails to read, that `NextEpoch` returns an error and no epoch, and that the path is left as found; sol's round-8 re-gate found nothing outstanding. |

## DoD pass (sol, task 3.2): NOT-READY → fixed

| ID | Sev | Finding | Fix |
|---|---|---|---|
| D1 | P1 | Closure verification outstanding (by design at this point). | Recorded in signoff §4 below, after this pass. |
| D2 | P2 | The implemented 500 `io_error` responses (GET: an unreadable/malformed counter; PUT: a write failure) were absent from the contract, so the generated types omitted them. | Both declared with the `Error` schema; clients regenerated (`CONTRACT_CHANGE=1 task codegen`, exit 0); a handler assertion for the malformed-counter 500 (the counter left as found). |
| D3 | P2 | The signoff's test inventory did not reconcile and the gate heading said rounds 1–8. | 165 = 153 before + 1 (the nanosecond ordering case in workspace-panels) + 11; rounds 1–9; the DoD row added. |
| D4 | P2 | Superseded wording: `{}` for a broken GET (design contract sketch + risk, tasks 1.3/2.2, the handler test's header), `layout.load()`/`appearance.load()` (the coordinator loads and calls `restore()`), a "stamp" in three comments, "ui-preferences persists it later" in the themes spec, an unused `initial` parameter, dead `saved_at` test inputs. | All rewritten to the coordinator/`(epoch, seq)` behaviour (task 2.2 rewritten in place, not annotated); the dead inputs replaced by `epoch`/`seq`-absent and `epoch`-zero cases; the parameter removed. |
| D5 | P2 | The pagehide tests asserted counts, not the flushed document or its pair. | The shared stub records every swallowed body (`window.__prefBodies`); the reversal test asserts the flush carries `{ left_mode: 'expanded' }` with the page's epoch and a seq greater than the held PUT's; the big pagehide test asserts both flushes' documents (`[rail, closed]`, then `[expanded, docked]`) and the second's pair. |
