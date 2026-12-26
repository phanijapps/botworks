# Design

## Context (measured — findings.md)

- The shell's preference stores: `app/layout.svelte.ts` — `left { mode:
  expanded|rail|hidden, lastShown: expanded|rail, width: 200–480 (260) }`,
  `right { mode: docked|closed, width: 280–560 (320), tab: work|context|null }`
  (plus view-scoped sets that are NOT preferences: `expandedSteps`,
  `autoOpened`); `app/appearance.svelte.ts` — `theme: graphite|violet|amber|
  teal|high-contrast`, `scheme: system|light|dark`. Both are `$state` with
  setters; the effective/derived values never leave the store.
- The daemon precedent: `distillation_handlers.go` — `GET/PUT /api/
  distillation`, `~/.zbot/config/distillation.json` via `ZBOT_HOME` (else
  `~/.zbot`), read fresh each call, PUT validates then writes temp + rename;
  tests drive the handlers with `httptest` over `t.TempDir()` as the home.
  The server's guard (`guard.go`) already requires JSON content type and a
  same-host Origin on mutations — the new PUT inherits it.
- The frontend client: `shared/api/client.ts` wraps `fetch` around the
  generated types (`getJSON`, typed PUT helpers); no hand-rolled shapes.
- Binding specs: desktop-shell "Offline preview" ("reloading resets UI
  state and no localStorage, sessionStorage, IndexedDB, or application
  cookies have been written") and "Theme preview" ("without a network
  request or persistent write") — both re-worded; `shell.spec.ts` "offline
  shell … no persistence" asserts the browser storages are empty — stays
  true and stays.

## Goals / Non-Goals

Goals: one daemon-owned file, one endpoint pair, typed by the contract;
the shell's preferred state round-trips (reload restores it when the daemon
answers; offline is today's behaviour); the measured viewport never
persists; a broken file never blocks startup; tests prove each. Non-Goals:
per-ward layouts, import/export, cross-machine sync, Wails chrome.

## The contract

```yaml
UiPreferences:
  type: object
  additionalProperties: false
  description: The daemon-owned `~/.zbot/config/ui.yaml` — the shell's
    PREFERRED layout and appearance (never measured widths). Every field
    is optional; absent means the shell's default.
  properties:
    layout:
      type: object
      additionalProperties: false
      properties:
        left_mode:        { type: string, enum: [expanded, rail, hidden] }
        left_width:       { type: integer, minimum: 200, maximum: 480 }
        left_last_shown:  { type: string, enum: [expanded, rail] }
        right_mode:       { type: string, enum: [docked, closed] }
        right_width:      { type: integer, minimum: 280, maximum: 560 }
        right_tab:        { type: string, enum: [work, context], nullable: true }
    appearance:
      type: object
      additionalProperties: false
      properties:
        theme:  { type: string, pattern: '^[a-z][a-z0-9-]{0,40}$' }   # the shell's registry decides
        scheme: { type: string, enum: [system, light, dark] }

/api/ui/preferences:
  get: 200 UiPreferences                      # missing/broken file → the reserved epoch only
  put: 200 UiPreferences · 400 Error          # validated; written atomically
      409 Error (stale_write) · 500 Error (io_error)
```

`GET` returns the document's fields plus the reserved `epoch` — only the
epoch when the file is missing or unparseable (the daemon logs a parse
failure at WARN with the path); it never writes the document, and an
unreadable or malformed counter is a 500 `io_error`. `PUT` is full-replace (the
shell sends the whole document); out-of-range → 400 `invalid_body` naming
the field; the stored document is what was validated. Decoding is strict
(one object, no unknown keys at any depth, not `null`, nothing after it).
No revision/ETag between clients (one operator, one daemon — last write
wins; D-P1) — amended below with a clock-free write order for overlapping
writes from ONE shell.

## The daemon

`internal/uiprefs`: `Path(home)`, `Load(home) (Preferences, error)` — a
missing file is `(zero, nil)`; a parse failure is `(zero, err)` surfaced as
"no preferences" by the handler; `Save(home, prefs)` writes the document
atomically (`MkdirAll(config, 0700)`, a temp file in the same directory
with 0600, `fsync`, `rename`), never a partial file. The write-order
counter lives in `config/ui.epoch` (one integer, written atomically by
`NextEpoch` on every GET — the document is never written on a read, so a
hand-edited or broken `ui.yaml` survives until the next save). YAML, human-readable, keys in the
contract's snake_case (`layout.left_mode: rail`), a header comment naming
the file ("Karta shell preferences — edited by the daemon; hand edits are
read on the next GET"). The handler (`ui_preferences_handlers.go`):
`GetUIPreferences` → `Load` → `writeJSON`; `PutUIPreferences` → decode the
generated type → validate (enum membership by the generated type's own
validation or explicit checks; widths in range) → `Save` → `writeJSON`
(the stored document). Validation lives in `uiprefs.Validate` so the
handler stays thin and the rule is unit-tested without HTTP.

The decision-identity fold-in (D-P5): `GetSessionState` already reads the
latest terminal analysis event (`LatestEventOfKind`); it now also returns
`intent_analysis_event: { id, execution_id, timestamp }` from that row.
The contract's `SessionState` gains the optional object.

## The shell

- `shared/api/client.ts`: `getUiPreferences()` and `putUiPreferences(prefs)`
  over the generated types (`getJSON` / a typed PUT), both returning
  `null` on failure (the shell treats "no answer" as "no preferences").
- **Load** (once, at App start, in parallel with the roster): the
  coordinator (`app/preferences.svelte.ts`) calls each store's `restore()`
  with every PRESENT field (so clamps/last-shown rules apply); the derived
  values follow. Offline → nothing happens; the stores keep their defaults.
  The load races the user: a user action before the answer arrives wins —
  `restore()` writes only UNTOUCHED fields (an explicit `touched` set per
  store, marked by every setter; a field toggled back to its default is
  still touched).
- **Save**: each store exposes a `snapshot()` of its preferred state; a
  tiny `app/preferences.svelte.ts` coordinator `$effect`s over both
  snapshots and PUTs the merged document, debounced 400 ms and coalesced
  (one in-flight PUT; a change during a PUT schedules one more). `pagehide`
  flushes a pending PUT with `keepalive: true`. A failed PUT is silent
  (the preference is still in memory) — no banner: it is a convenience,
  not data.
- **Never persisted**: `viewport.w`, the derived widths, `drawer`,
  `right.expandedSteps`/`autoOpened` (view state). A test asserts the PUT
  body after a drag contains `left_width` = the PREFERENCE (clamped) and no
  viewport field.
- Theme: the registry validates on load — an unknown `theme` → Graphite.

## Amendment at implementation (D-P1, recorded 2026-11-28 — gates G1 rounds 2–6)

Last write wins needs a definition of "last" when PUTs overlap: the pagehide
flush is sent while an ordinary PUT is still in flight, and aborting the
browser request does not undo a write the daemon already received. Five
review rounds showed that no wall-clock stamp can define it (millisecond
collisions, clock corrections before or after a reload, a stored stamp
ahead of the clock). Write order is therefore CLOCK-FREE, in the contract:

- `UiPreferences.epoch` — on GET, the epoch the daemon RESERVES for the
  calling page (a monotonic counter persisted in its own one-line file,
  `config/ui.epoch`, strictly above every epoch ever reserved or accepted;
  a missing or broken document is just the reservation, and GET never
  writes the document — the whole read → reserve → respond runs under the
  preferences lock, so two loading pages never share an epoch and a GET can
  never overwrite an accepted write). On PUT, the page's reserved epoch —
  required.
- `UiPreferences.seq` — on PUT, the page's strictly increasing write
  number — required; absent on GET.
- The document file keeps `write_epoch`/`write_seq` (the last accepted
  pair); the daemon accepts a PUT only when `(epoch, seq)` is greater than
  it (409 `stale_write` otherwise), inside one serialized load → compare →
  save section. So a page's own writes keep their order
  (the flush is a later seq than any PUT it pre-empts), and a page loaded
  later — a higher epoch — always outranks an older page, whatever the
  clock did. This is not an ETag: no lost-update detection between
  clients; only write ORDER within and across one shell's pages, which
  D-P1's "last write wins" presupposed. PUT decoding is strict (one JSON
  value, no unknown keys at any depth, not `null`, explicit `null` refused
  for every field but `right_tab`); the PUT body type is the contract's
  `UiPreferences` with `epoch` and `seq` required (`allOf`), and the TS
  wrapper takes the generated operation body (a compile-time check
  rejects the GET shape).

Also at implementation: the save debounce is TRAILING (every change
restarts the 400 ms window), a change undone before the window closes is
never sent, a reversal while a PUT is in flight is still sent after it —
including by the pagehide flush — and "untouched" is an explicit per-store
set (not "at default"). Residual: none in the ordering. A page that keeps
running after a newer page loaded (two windows on one daemon) has the
lower epoch and its saves are silently stale — single-window product.

## Risks

1. **The load overwrites a user action that raced it** → per-store dirty
   tracking; a spec fires a toggle before the mocked GET answers.
2. **A PUT storm while dragging** → the separator changes the preference on
   every pointer move; debounce 400 ms + coalescing keeps one PUT per
   gesture; a spec counts PUTs during a drag (≤ 2).
3. **A corrupt file** → defaults + a WARN; the shell never shows an error;
   a handler test feeds garbage and gets the reserved epoch only, with the
   broken file left untouched until the next PUT.
4. **Contract drift** → `task codegen` regenerates both clients;
   `task verify` compares.
5. **Scope**: the decision-identity fold-in is one task pair (backend
   field, frontend ordering) with its own tests — separable if D-P5 is
   declined.

## Decisions — recommended

- **D-P1** — one endpoint pair and one file for both stores; full-replace
  PUT; no revision/ETag (last write wins).
- **D-P2** — `~/.zbot/config/ui.yaml`, YAML, atomic temp + rename, 0600,
  human-editable (read on the next GET); missing/unparseable → defaults,
  never an error.
- **D-P3** — `theme` is a validated slug, not a contract enum (new themes
  do not need a contract change); the shell falls back to Graphite on an
  unknown slug.
- **D-P4** — save policy: on user action, debounced 400 ms + coalesced,
  `pagehide` flush with `keepalive`; failed PUTs silent; load applies only
  fields the user has not touched yet; measured widths never sent.
- **D-P5** — fold in `SessionState.intent_analysis_event` in this contract
  pass (recommended: one `CONTRACT_CHANGE` cycle; closes the workspace-
  panels residual and removes the 500 ms grace).
- **D-P6** — the spec re-wording: "the SHELL writes no browser storage;
  the daemon may remember preferences under `~/.zbot`".
